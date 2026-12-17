#requires -Version 5.1
$ErrorActionPreference = 'Stop'
$backend = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$tempRoot = [IO.Path]::GetTempPath()
$fixture = Join-Path $tempRoot ('gozero-gen-test-' + [guid]::NewGuid().ToString('N'))
$gen = Join-Path $fixture 'data/scripts/gen.ps1'
$api = Join-Path $fixture 'application/admin/api'
$desc = Join-Path $api 'desc/admin.api'
$handler = Join-Path $api 'internal/handler'
$bin = Join-Path $fixture 'bin'
$calls = Join-Path $bin 'calls'
$oldPath, $oldTmp, $oldTemp = $env:PATH, $env:TMP, $env:TEMP
$oldModelDsn = $env:MODEL_DSN

function Assert-GenerationFailure([scriptblock]$Run, [string]$Expected) {
    $output = @()
    try {
        & $Run *>&1 | ForEach-Object { $output += "$_" }
    } catch {
        if (($_.Exception.Message + ($output -join ' ')).Contains('dsn-marker')) { throw '生成过程泄露了连接信息。' }
        if ($_.Exception.Message -notmatch $Expected) { throw }
        return
    }
    throw "未按预期拒绝生成 $Expected"
}

function Set-ToolStub([string]$Tool, [string]$Version, [string]$Body = 'exit /b 0') {
    $script = "@echo off`r`nif `"%1`"==`"--version`" (echo $Version& exit /b 0)`r`necho %1 %2>>`"%~dp0calls`"`r`n$Body`r`n"
    [IO.File]::WriteAllText((Join-Path $bin "$Tool.cmd"), $script, [Text.Encoding]::ASCII)
}

New-Item -ItemType Directory -Path $fixture | Out-Null
try {
    $env:MODEL_DSN = $null
    $env:TMP = $env:TEMP = (New-Item -ItemType Directory -Path (Join-Path $fixture 'tmp')).FullName
    foreach ($path in @('data/scripts', 'application/admin/api/desc', 'application/admin/rpc/desc', 'bin')) {
        New-Item -ItemType Directory -Path (Join-Path $fixture $path) -Force | Out-Null
    }
    Copy-Item -LiteralPath (Join-Path $backend 'data/scripts/gen.ps1') -Destination $gen
    [IO.File]::WriteAllText((Join-Path $fixture 'go.mod'), "module go-zero-admin`ngo 1.27.0`n")
    [IO.File]::WriteAllText((Join-Path $fixture 'application/admin/rpc/desc/admin.proto'), '')

    # 真实 goctl 覆盖带版本头的自定义入口、整批拒绝、换行及签名刷新。
    $spec = @'
syntax = "v1"
type PingReq {}
type PingResp {}
@server (
    group: health
)
service admin {
    @handler ping
    get /ping (PingReq) returns (PingResp)
    @handler ready
    get /ready returns (PingResp)
}
'@
    [IO.File]::WriteAllText($desc, $spec)
    & $gen api | Out-Null
    $ping = Join-Path $handler 'health/ping_handler.go'
    $ready = Join-Path $handler 'health/ready_handler.go'
    $original = [IO.File]::ReadAllText($ping).Replace("`r`n", "`n").Replace("`n", "`r`n")
    [IO.File]::WriteAllText($ping, $original)
    $custom = [IO.File]::ReadAllText($ready).Replace('httpx.OkJsonCtx(r.Context(), w, resp)', 'w.Write(resp.Content)')
    [IO.File]::WriteAllText($ready, $custom)
    [IO.File]::WriteAllText($desc, $spec.Replace('get /ping (PingReq) returns (PingResp)', 'get /ping'))
    $routes = Join-Path $handler 'routes.go'
    [IO.File]::WriteAllText($routes, 'untouched')
    Assert-GenerationFailure { & $gen api -RefreshHandlers 'health/ping_handler.go','health/ready_handler.go' } '临时目录生成后手动合并'
    Assert-GenerationFailure { & $gen api -RefreshHandlers '../outside_handler.go' } '不允许刷新'
    if ([IO.File]::ReadAllText($routes) -cne 'untouched' -or [IO.File]::ReadAllText($ping) -cne $original -or
        [IO.File]::ReadAllText($ready) -cne $custom) { throw '拒绝刷新时工作区被修改。' }
    # 只解析请求、未传给 logic 的自定义校验看似模板代码，仍须保护。
    [IO.File]::WriteAllText($ping, $original.Replace('l.Ping(&req)', 'l.Ping()'))
    Assert-GenerationFailure { & $gen api -RefreshHandlers 'health/ping_handler.go' } '临时目录生成后手动合并'
    [IO.File]::WriteAllText($ping, $original)
    & $gen api -RefreshHandlers 'health/ping_handler.go' | Out-Null
    if (-not [IO.File]::ReadAllText($ping).Contains('err := l.Ping()') -or
        -not [IO.File]::ReadAllText($ping).Contains('httpx.Ok(w)') -or [IO.File]::ReadAllText($ready) -cne $custom) {
        throw '未按显式范围刷新普通 handler。'
    }

    # 隔离 PATH，不连接数据库，不依赖 CI 安装 protoc。
    $env:PATH = $bin
    Set-ToolStub goctl 'goctl version 1.10.20 windows/amd64'
    Assert-GenerationFailure { & $gen api } 'goctl.*1\.10\.2'
    Assert-GenerationFailure { & $gen model admin sys_user } '-Dsn'
    Assert-GenerationFailure { & $gen model admin sys_user -Dsn '  ' } '-Dsn'
    $testDsn = 'root:dsn-marker@tcp(127.0.0.1:1)/gozero_admin'
    Assert-GenerationFailure { & $gen model admin sys_user -Dsn ($testDsn + '_new') } 'gozero_admin'
    Assert-GenerationFailure { & $gen check-models -Dsn ($testDsn + '?parseTime=true') } '查询参数'
    Set-ToolStub goctl 'goctl version 1.10.2 windows/amd64' 'exit /b 3'
    Assert-GenerationFailure { & $gen model admin '*' -Dsn $testDsn } '表名'
    Set-ToolStub protoc 'libprotoc 3.19.40'
    Assert-GenerationFailure { & $gen rpc admin } 'protoc.*3\.19\.4'
    Set-ToolStub protoc 'libprotoc 3.19.4'
    Set-ToolStub protoc-gen-go 'protoc-gen-go.exe v1.36.11'
    Set-ToolStub protoc-gen-go-grpc 'protoc-gen-go-grpc 1.6.1'
    Assert-GenerationFailure { & $gen rpc admin } 'protoc-gen-go.*1\.36\.12'
    Set-ToolStub protoc-gen-go 'protoc-gen-go.exe v1.36.12'
    Assert-GenerationFailure { & $gen rpc admin } 'protoc-gen-go-grpc.*1\.6\.2'
    if (Test-Path -LiteralPath $calls) { throw '版本或连接参数检查失败后仍调用了生成器。' }
    Assert-GenerationFailure { & $gen api -RefreshHandlers 'health/ping_handler.go' } 'admin\.api 校验失败'
    Assert-GenerationFailure { & $gen swagger } 'admin\.api 校验失败'
    if (([IO.File]::ReadAllLines($calls) -join ',') -ne 'api validate,api validate') { throw '生成前未执行 API 校验。' }
    Set-ToolStub goctl 'goctl version 1.10.2 windows/amd64' "if `"%2`"==`"validate`" exit /b 0`r`nexit /b 3"
    $before = (Get-FileHash -LiteralPath $ping).Hash
    Assert-GenerationFailure { & $gen api -RefreshHandlers 'health/ping_handler.go' } 'goctl api generation failed'
    if ($before -ne (Get-FileHash -LiteralPath $ping).Hash) { throw '生成失败破坏了已有文件。' }
    [IO.File]::WriteAllText($calls, '')
    Set-ToolStub goctl 'goctl version 1.10.2 windows/amd64' "echo dsn-marker`r`necho dsn-marker 1>&2`r`nexit /b 4"
    Assert-GenerationFailure { & $gen model admin sys_user -Dsn $testDsn } 'goctl model.*4'
    Set-ToolStub goctl 'goctl version 1.10.2 windows/amd64'
    Set-ToolStub protoc-gen-go-grpc 'protoc-gen-go-grpc 1.6.2'
    Set-ToolStub go 'go' 'exit /b 1'
    Assert-GenerationFailure { & $gen rpc admin } 'RPC 注册核对失败'
    Set-ToolStub go 'go'
    & $gen rpc admin
    $env:MODEL_DSN = $testDsn
    & $gen model admin sys_user
    & $gen swagger
    # cmd.exe 会将 -mod=readonly 的等号视作参数分隔符。
    if (([IO.File]::ReadAllLines($calls) -join ',') -ne 'model mysql,rpc protoc,run -mod,rpc protoc,run -mod,model mysql,api validate,api swagger') {
        throw '生成器调用次序不符。'
    }
    foreach ($module in @('admin','app','ai','tenant','file')) {
        $models = New-Item -ItemType Directory -Path (Join-Path $fixture "application/$module/rpc/internal/model") -Force
        [IO.File]::WriteAllText((Join-Path $models.FullName 'fixture_model_gen.go'), 'unchanged')
    }
    Assert-GenerationFailure { & $gen check-models -Dsn $testDsn } 'fixture_model_gen.go'
    if ([IO.File]::ReadAllText((Join-Path $models.FullName 'fixture_model_gen.go')) -cne 'unchanged') {
        throw '检查生成差异不能覆盖工作区。'
    }
    Write-Host '生成脚本回归通过。'
} finally {
    $env:MODEL_DSN = $oldModelDsn
    $env:PATH, $env:TMP, $env:TEMP = $oldPath, $oldTmp, $oldTemp
    $resolved = [IO.Path]::GetFullPath($fixture)
    if (-not $resolved.StartsWith((Join-Path $tempRoot 'gozero-gen-test-'), [StringComparison]::OrdinalIgnoreCase)) {
        throw '拒绝清理越界的测试目录。'
    }
    Remove-Item -LiteralPath $resolved -Recurse -Force
}
