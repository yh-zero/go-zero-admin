#requires -Version 5.1
# go-zero-admin 代码生成入口（api / rpc / model / swagger）
#
#   .\data\scripts\gen.ps1 api                  生成 API 代码（官方默认模板，无 -home）
#   .\data\scripts\gen.ps1 rpc <module>         生成 RPC 代码（admin|app|file|ai|tenant）
#   .\data\scripts\gen.ps1 model <module> <table> -Dsn $env:MODEL_DSN  从已导入完整初始化 SQL 的新开发库生成带缓存的 model
#   .\data\scripts\gen.ps1 swagger              生成 Swagger（官方原生输出）
#
# 工具版本见下方生成前检查。生成后请检查差异，保留手写业务逻辑。
[CmdletBinding()]
param(
    [Parameter(Position = 0)][ValidateSet('api', 'rpc', 'model', 'swagger')][string]$Command,
    [Parameter(Position = 1)][string]$Name,
    [Parameter(Position = 2)][string]$Arg,
    [string]$Dsn,
    [string[]]$RefreshHandlers = @()
)

$ErrorActionPreference = 'Stop'
$projectRoot = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$modules = @('admin', 'app', 'file', 'ai', 'tenant')
$apiDir = 'application/admin/api'
$apiFile = "$apiDir/desc/admin.api"
$handlerDir = "$apiDir/internal/handler"

function Assert-ToolVersion([string]$Tool, [string]$Expected) {
    $prefix = switch ($Tool) {
        'goctl' { 'goctl(?:\.exe)? version' }
        'protoc' { 'libprotoc' }
        default { [regex]::Escape($Tool) + '(?:\.exe)?' }
    }
    $output = (& $Tool --version | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $output -cnotmatch "^$prefix v?(\d+\.\d+(?:\.\d+)?)(?: \S+)?$") {
        throw "无法识别 $Tool --version 的结果，请检查工具安装。"
    }
    if ($Matches[1] -ne $Expected) {
        $message = "$Tool 版本为 $($Matches[1])，项目使用 $Expected。"
        if ($Tool -ne 'protoc') { throw $message }
        Write-Warning ($message + '请核对生成的 pb 文件版本头。')
    }
}

# 比对完整文件。仅当调用签名与默认的解析、响应片段对应时，才忽略这些签名差异。
function Get-HandlerShape([string]$Code) {
    $code = $Code.Replace("`r`n", "`n")
    if ($code -cnotmatch '(?m)^\t\t(resp, )?err := l\.(\w+)\((&req)?\)$') { return $code }
    $call = $Matches
    if ($call[3]) {
        $import = '(?m)^(\t"[\w./-]+/internal/)svc"\n\1types"\n'
        $parser = '(?m)^\t\tvar req types\.\w+\n' +
            '\t\tif err := httpx\.Parse\(r, &req\); err != nil \{\n' +
            '\t\t\thttpx\.ErrorCtx\(r\.Context\(\), w, err\)\n\t\t\treturn\n\t\t\}\n\n(?=\t\tl := )'
        if ($code -cnotmatch $import -or $code -cnotmatch $parser) { return $code }
        $code = $code -creplace $import, ('$1svc"' + "`n") -creplace $parser, ''
    }
    if ($call[1]) {
        $response = 'httpx.OkJsonCtx(r.Context(), w, resp)'
        if (-not $code.Contains($response)) { return $code }
        $code = $code.Replace($response, 'httpx.Ok(w)')
    }
    return $code.Replace($call[0], "`t`terr := l.$($call[2])()")
}

function Invoke-ApiGeneration {
    & goctl api go -api $apiFile -dir $apiDir -style go_zero
    if ($LASTEXITCODE -ne 0) { throw 'goctl api generation failed.' }
}

function Get-HandlerUpdates {
    $updates = @{}
    foreach ($relativePath in $RefreshHandlers) {
        if ($relativePath -cnotmatch '^(?:\w+[/\\])*\w+_handler\.go\z') { throw "不允许刷新 handler $relativePath" }
        $target = $projectRoot
        foreach ($part in ("$handlerDir/$relativePath" -split '[/\\]')) {
            $target = Join-Path $target $part
            if ((Get-Item -LiteralPath $target).Attributes -band [IO.FileAttributes]::ReparsePoint) {
                throw "不允许通过链接刷新 handler $relativePath"
            }
        }
        $updates[$target] = @{ Path = $relativePath; Original = [IO.File]::ReadAllBytes($target) }
    }
    if (-not $updates.Count) { return $updates }

    # goctl 还会格式化 .api 并备份到临时目录。预生成只使用独立副本，整批通过后才写工作区。
    $tempRoot = [IO.Path]::GetTempPath()
    $scratch = Join-Path $tempRoot ('gozero-gen-' + [guid]::NewGuid().ToString('N'))
    $oldTmp, $oldTemp = $env:TMP, $env:TEMP
    New-Item -ItemType Directory -Path $scratch | Out-Null
    try {
        # Go 忽略系统临时目录根部的 go.mod，缓存必须与临时模块分开。
        $env:TMP = $env:TEMP = (New-Item -ItemType Directory -Path (Join-Path $scratch 'tmp')).FullName
        $dest = New-Item -ItemType Directory -Path (Join-Path $scratch $apiDir) -Force
        Copy-Item -LiteralPath 'go.mod' -Destination $scratch
        Copy-Item -LiteralPath "$apiDir/desc" -Destination $dest.FullName -Recurse
        Push-Location -LiteralPath $scratch
        try { Invoke-ApiGeneration | Out-Null } finally { Pop-Location }
        foreach ($entry in $updates.Values) {
            $generated = Join-Path $scratch "$handlerDir/$($entry.Path)"
            if (-not (Test-Path -LiteralPath $generated -PathType Leaf)) {
                throw "未生成 handler $($entry.Path)，请在临时目录生成后手动合并。"
            }
            $entry.Generated = [IO.File]::ReadAllBytes($generated)
            $before = Get-HandlerShape ([Text.Encoding]::UTF8.GetString($entry.Original))
            $after = Get-HandlerShape ([Text.Encoding]::UTF8.GetString($entry.Generated))
            if (-not $before.Equals($after)) {
                throw "handler $($entry.Path) 与默认模板不符，请在临时目录生成后手动合并。"
            }
        }
        return $updates
    } finally {
        $env:TMP, $env:TEMP = $oldTmp, $oldTemp
        $resolved = [IO.Path]::GetFullPath($scratch)
        if (-not $resolved.StartsWith((Join-Path $tempRoot 'gozero-gen-'), [StringComparison]::OrdinalIgnoreCase)) {
            throw '拒绝清理越界的预生成目录。'
        }
        Remove-Item -LiteralPath $resolved -Recurse -Force
    }
}

Push-Location -LiteralPath $projectRoot
try {
    if ($Command -eq 'model' -and [string]::IsNullOrWhiteSpace($Dsn)) {
        throw '生成 model 必须显式传入非空 -Dsn，指向已导入完整初始化 SQL 的新开发库。'
    }
    Assert-ToolVersion goctl '1.10.2'
    if ($Command -in 'api', 'swagger') {
        & goctl api validate --api $apiFile
        if ($LASTEXITCODE -ne 0) { throw 'admin.api 校验失败。' }
    }
    switch ($Command) {
        'api' {
            $updates = Get-HandlerUpdates
            Invoke-ApiGeneration
            $written = @()
            try {
                foreach ($target in $updates.Keys) {
                    $entry = $updates[$target]
                    if (-not [Linq.Enumerable]::SequenceEqual([IO.File]::ReadAllBytes($target), $entry.Original)) {
                        throw "生成期间 handler 已修改，停止刷新 $($entry.Path)"
                    }
                    $written += $target
                    [IO.File]::WriteAllBytes($target, $entry.Generated)
                }
            } catch {
                foreach ($target in $written) { [IO.File]::WriteAllBytes($target, $updates[$target].Original) }
                throw
            }
        }
        'rpc' {
            if ($modules -notcontains $Name) { throw ('Usage: gen.ps1 rpc <module>  (' + ($modules -join '|') + ')') }
            $rpcDir = 'application/' + $Name + '/rpc'
            $proto = Join-Path $rpcDir ('desc/' + $Name + '.proto')
            if (-not (Test-Path -LiteralPath $proto -PathType Leaf)) { throw ('proto not found: ' + $proto) }
            Assert-ToolVersion protoc '3.19.4'
            Assert-ToolVersion protoc-gen-go '1.36.12'
            Assert-ToolVersion protoc-gen-go-grpc '1.6.2'

            & goctl rpc protoc $proto --go_out=$rpcDir --go-grpc_out=$rpcDir --zrpc_out=$rpcDir -m --style go_zero --name-from-filename
            if ($LASTEXITCODE -ne 0) { throw 'goctl rpc generation failed.' }

            # goctl 跳过已有 main，生成后核对服务注册。
            $mainFile = Join-Path $rpcDir ($Name + '.go')
            if (-not (Test-Path $mainFile)) { $mainFile = Join-Path $rpcDir 'pb.go' }
            if (Test-Path $mainFile) {
                $content = Get-Content $mainFile -Raw
                $protoContent = Get-Content $proto -Raw
                $svcPattern = [regex]'(?m)^service\s+(\w+)'
                $allServices = @($svcPattern.Matches($protoContent) | ForEach-Object { $_.Groups[1].Value })
                $missing = @($allServices | Where-Object { $content.IndexOf('Register' + $_ + 'Server') -lt 0 })
                if ($missing.Count -gt 0) {
                    Write-Host ''
                    Write-Host ('[警告] 以下 service 未在 ' + (Split-Path $mainFile -Leaf) + ' 注册（goctl 对已有 main 文件跳过生成）：') -ForegroundColor Yellow
                    foreach ($s in $missing) {
                        $pkg = $s.Substring(0,1).ToLower() + $s.Substring(1)
                        Write-Host ('  pb.Register' + $s + 'Server(grpcServer, ' + $pkg + 'Server.New' + $s + 'Server(ctx))') -ForegroundColor Yellow
                    }
                    Write-Host '请手动添加上述注册行后重新构建。' -ForegroundColor Yellow
                }
            }
        }
        'model' {
            if ($modules -notcontains $Name) { throw ('Usage: gen.ps1 model <module> <table>  (' + ($modules -join '|') + ')') }
            if (-not $Arg) { throw 'Usage: gen.ps1 model <module> <table>' }
            $modelDir = 'application/' + $Name + '/rpc/internal/model'
            # PS 5.1 在 Stop 下会将原生命令 stderr 直接抛出，其中可能包含连接信息。
            try {
                $ErrorActionPreference = 'Continue'
                & goctl model mysql datasource --dir $modelDir --table $Arg --cache true -style go_zero --url $Dsn *> $null
                $modelExit = $LASTEXITCODE
            } finally {
                $ErrorActionPreference = 'Stop'
            }
            if ($modelExit -ne 0) { throw "goctl model 生成失败，退出码 $modelExit，请检查开发库连接及表名。" }
        }
        'swagger' {
            & goctl api swagger --api $apiFile --dir data/api/generated
            if ($LASTEXITCODE -ne 0) { throw 'goctl swagger generation failed.' }
        }
        default {
            Write-Host 'Usage: gen.ps1 <api|rpc|model|swagger> [args...]'
            exit 1
        }
    }
} finally {
    Pop-Location
}
