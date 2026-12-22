#requires -Version 7.0
# ./data/scripts/benchmark.ps1 [-Samples 50] [-Database [-Users 10000] [-Departments 100] [-AuditRows 1000000]]
# 默认只测内存权限和本机 HTTP。-Database 为本轮独立创建 MySQL、Redis，不复用平台服务。
[CmdletBinding()]
param(
    [switch]$Database,
    [ValidateRange(1, 10000)][int]$Samples = 50,
    [ValidateRange(0, 1000000)][int]$Users = 0,
    [ValidateRange(0, 1000)][int]$Departments = 0,
    [ValidateRange(0, 10000000)][int]$AuditRows = 0
)

$ErrorActionPreference = 'Stop'
$root = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$name = 'gozero-bench-' + [guid]::NewGuid().ToString('N')
$label = "gozero.benchmark=$name"
$scaled = ($Users + $Departments + $AuditRows) -gt 0
if ($scaled -and -not $Database) { throw '增加基准样本必须指定 -Database 使用隔离容器。' }
$saved = @{}
foreach ($key in @('MYSQL_ROOT_PASSWORD', 'MYSQL_PWD', 'GOZERO_BENCH_DSN', 'GOZERO_BENCH_REDIS', 'GOZERO_BENCH_NAME', 'GOZERO_BENCH_REDIS_ID', 'GOZERO_BENCH_EXPORT_ROWS')) {
    $saved[$key] = [Environment]::GetEnvironmentVariable($key)
}

# Docker 引擎异常时，单次 run 或 exec 也可能一直等待。只终止本次启动的客户端。
function Invoke-BenchmarkDocker([string[]]$Arguments, [int]$Timeout = 30, [switch]$Probe) {
    $start = [Diagnostics.ProcessStartInfo]::new('docker')
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardOutput = $start.RedirectStandardError = $true
    foreach ($arg in $Arguments) { $start.ArgumentList.Add($arg) }
    $process = [Diagnostics.Process]::Start($start)
    try {
        $output = $process.StandardOutput.ReadToEndAsync()
        $null = $process.StandardError.ReadToEndAsync()
        if (-not $process.WaitForExit($Timeout * 1000)) {
            $process.Kill()
            throw "本轮 $name 的 docker $($Arguments[0]) 等待超时。"
        }
        if ($process.ExitCode -ne 0) {
            if ($Probe) { return '' }
            throw "本轮 $name 的 docker $($Arguments[0]) 执行失败，退出码 $($process.ExitCode)。"
        }
        return $output.GetAwaiter().GetResult().Trim()
    } finally {
        $process.Dispose()
    }
}

function Start-BenchmarkContainer([string]$Image, [int]$Port, [string[]]$Options) {
    $run = @('run', '--rm', '-d', '--name', "$name-$Port", '--hostname', $name, '--label', $label, '-p', "127.0.0.1::$Port")
    $id = Invoke-BenchmarkDocker ($run + $Options + $Image) -Timeout 180
    if ($id -notmatch '^[0-9a-f]{64}$') { throw "隔离容器 $Image 启动失败。" }
    $address = Invoke-BenchmarkDocker @('port', $id, "$Port/tcp")
    if ($address -notmatch '^127\.0\.0\.1:\d+$') { throw "$Image 临时端口异常。" }
    return @{ Id = $id; Address = $address }
}

function Invoke-BenchmarkSQL([string]$Query, [switch]$Probe) {
    Invoke-BenchmarkDocker @('exec','-e','MYSQL_PWD',$mysql.Id,'mysql','--protocol=tcp','-h127.0.0.1',
        '-uroot','-Dgozero_admin','-Nse',$Query) -Timeout 120 -Probe:$Probe
}

# 隔离库每批最多 5 万行，逐批校验受影响行数。仅传入经过范围校验的整数与固定 SQL。
function Add-BenchmarkRows([int]$Count, [string]$Target, [string]$Columns) {
    for ($offset = 0; $offset -lt $Count; $offset += 50000) {
        $size = [Math]::Min(50000, $Count - $offset)
        $query = @"
SET SESSION cte_max_recursion_depth=50001;
INSERT INTO $Target
WITH RECURSIVE seq(n) AS (SELECT $offset+1 UNION ALL SELECT n+1 FROM seq WHERE n<$offset+$size)
SELECT $Columns FROM seq;
SELECT ROW_COUNT();
"@
        if ((Invoke-BenchmarkSQL $query) -ne "$size") { throw "基准表 $Target 写入数量不符。" }
    }
}

Push-Location -LiteralPath $root
try {
    $packages = @('./pkg/casbinauth', './application/admin/api/internal/handler/health')
    if ($Database) {
        $timer = [Diagnostics.Stopwatch]::StartNew()
        $env:MYSQL_PWD = $env:MYSQL_ROOT_PASSWORD = [guid]::NewGuid().ToString('N') + [guid]::NewGuid().ToString('N')
        $init = Join-Path $root 'data/db/init/mysql-all.sql'
        # 大样本改用随容器移除的匿名卷，避免占满默认内存盘。
        $storage = if ($scaled) { @('--mount','type=volume,target=/var/lib/mysql') } else { @('--tmpfs','/var/lib/mysql:rw,size=1g') }
        $mysql = Start-BenchmarkContainer 'mysql:9.7' 3306 ($storage + @(
            '--mount', "type=bind,source=$init,target=/docker-entrypoint-initdb.d/001-init.sql,readonly",
            '-e', 'MYSQL_ROOT_PASSWORD'
        ))
        $redis = Start-BenchmarkContainer 'redis:8' 6379 @('--tmpfs', '/data:rw,size=64m')
        Write-Host "$name MySQL $($mysql.Address) Redis $($redis.Address)"
        do {
            if ($timer.Elapsed.TotalSeconds -gt 180) { throw '隔离库未就绪。' }
            Start-Sleep -Milliseconds 500
            $version = Invoke-BenchmarkSQL 'SELECT VERSION() FROM schema_migrations WHERE dirty=0' -Probe
            $mysqlReady = $version -match '^9\.7\.\d+$'
            $info = Invoke-BenchmarkDocker @('exec',$redis.Id,'redis-cli','INFO','server') -Probe
            $redisReady = $info -match '(?m)^redis_version:(8\.\d+\.\d+)\s*$'
        } until ($mysqlReady -and $redisReady)
        $readyMs = $timer.ElapsedMilliseconds
        $redisVersion = $Matches[1]
        Write-Host "从创建容器至就绪 $readyMs ms，MySQL $version，Redis $redisVersion。"
        if ($info -notmatch '(?m)^run_id:([a-f0-9]{40})\s*$') { throw '未识别隔离 Redis 实例。' }
        $env:GOZERO_BENCH_REDIS_ID = $Matches[1]
        $env:GOZERO_BENCH_NAME = $name
        $env:GOZERO_BENCH_DSN = "root:$($env:MYSQL_ROOT_PASSWORD)@tcp($($mysql.Address))/gozero_admin?parseTime=true&loc=UTC&timeout=5s&readTimeout=5s"
        $env:GOZERO_BENCH_REDIS = $redis.Address
        $space = "SELECT SUM(FILE_SIZE) FROM information_schema.INNODB_TABLESPACES WHERE NAME LIKE 'gozero_admin/%'"
        $before = [long](Invoke-BenchmarkSQL $space)
        # 默认读取一个完整批次。独立的导出模块排除写入基准和预热产生的事件。
        if ($AuditRows -eq 0) { $AuditRows = 256 }
        $exportRows = [Math]::Min($AuditRows, 10000)
        $env:GOZERO_BENCH_EXPORT_ROWS = "$exportRows"
        Write-Host "新增样本 用户 $Users，部门 $Departments，审计 $AuditRows"
        Add-BenchmarkRows $Departments 'sys_dept(id,parent_id,name,path)' "1000000+n,1,CONCAT('bench-dept-',n),CONCAT('/1/',1000000+n,'/')"
        $dept = if ($Departments) { "1000001+MOD(n-1,$Departments)" } else { '1' }
        Add-BenchmarkRows $Users 'sys_user(username,password_hash,dept_id)' "CONCAT('bench-user-',n),'',$dept"
        Add-BenchmarkRows $AuditRows 'sys_audit_log(user_id,module,action,method,path)' "1,IF(n>$AuditRows-$exportRows,'benchmark-export','benchmark'),'read','GET',CONCAT('/bench/',n)"
        $seeded = [long](Invoke-BenchmarkSQL $space)
        $packages += @('./application/admin/rpc/internal/model', './pkg/jwtx', './application/admin/rpc/internal/logic/authservice',
            './application/admin/api/internal/handler/audit')
    }
    & go version
    if ($LASTEXITCODE -ne 0) { throw '无法确认 Go 版本。' }
    & go test -mod=readonly -p 1 -count=1 -run '^$' -bench '^(BenchmarkAdmin|BenchmarkAuditCSVExport)' -benchmem -benchtime "${Samples}x" @packages
    if ($LASTEXITCODE -ne 0) { throw '基础路径基准失败。' }
    if ($Database) {
        $after = [long](Invoke-BenchmarkSQL $space)
        Write-Host "InnoDB 表空间字节数 初始 $before，造数后 $seeded，基准后 $after，共增长 $($after-$before)。"
        # 只输出测量白名单，避免归档连接串或容器环境变量。
        $summary = [ordered]@{
            mysql = $version; redis = $redisVersion; readyMs = $readyMs
            mysqlImage = Invoke-BenchmarkDocker @('inspect', '--format', '{{.Image}}', $mysql.Id)
            redisImage = Invoke-BenchmarkDocker @('inspect', '--format', '{{.Image}}', $redis.Id)
            storage = if ($scaled) { 'volume' } else { 'tmpfs' }
            users = $Users; departments = $Departments; auditRows = $AuditRows
            beforeBytes = $before; seededBytes = $seeded; afterBytes = $after
        }
        Write-Host ('BENCH_DB ' + ($summary | ConvertTo-Json -Compress))
    }
} finally {
    Pop-Location
    foreach ($key in $saved.Keys) { [Environment]::SetEnvironmentVariable($key, $saved[$key]) }
    if ($Database) {
        $ids = Invoke-BenchmarkDocker @('ps','-aq','--no-trunc','--filter',"label=$label")
        if ($ids) {
            $targets = $ids -split '\r?\n'
            if ($targets -notmatch '^[0-9a-f]{64}$') { throw "隔离容器 $name 的 ID 异常。" }
            $null = Invoke-BenchmarkDocker (@('rm','-f','-v') + $targets)
        }
    }
}
