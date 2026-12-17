#requires -Version 5.1
# go-zero-admin 代码生成入口（api / rpc / model / check-models / swagger）
#
#   .\data\scripts\gen.ps1 api                  生成 API 代码（官方默认模板，无 -home）
#   .\data\scripts\gen.ps1 rpc <module>         生成 RPC 代码（admin|app|file|ai|tenant）
#   .\data\scripts\gen.ps1 model <module> <table> -Dsn $env:MODEL_DSN  从已导入完整初始化 SQL 的新开发库生成带缓存的 model
#   .\data\scripts\gen.ps1 check-models -Dsn $env:MODEL_DSN  在临时目录重新生成并核对各模块 model
#   .\data\scripts\gen.ps1 swagger              生成 Swagger（官方原生输出）
#
# 工具版本见下方生成前检查。生成后请检查差异，保留手写业务逻辑。
[CmdletBinding()]
param(
    [Parameter(Position = 0)][ValidateSet('api', 'rpc', 'model', 'check-models', 'swagger')][string]$Command,
    [Parameter(Position = 1)][string]$Name,
    [Parameter(Position = 2)][string]$Arg,
    [string]$Dsn = $env:MODEL_DSN,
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
        throw "$Tool 版本为 $($Matches[1])，项目使用 $Expected。"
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

function Invoke-ModelGeneration([string]$ModelDir, [string]$Tables) {
    if ($Tables -cnotmatch '\A[a-z][a-z0-9_]*(?:,[a-z][a-z0-9_]*)*\z') {
        throw '请显式指定小写表名，多个表名用逗号分隔。'
    }
    # PS 5.1 在 Stop 下会将原生命令 stderr 直接抛出，其中可能包含连接信息。
    try {
        $ErrorActionPreference = 'Continue'
        & goctl model mysql datasource --dir $ModelDir --table $Tables --cache true -style go_zero --url $Dsn *> $null
        $modelExit = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = 'Stop'
    }
    if ($modelExit -ne 0) { throw "goctl model 生成失败，退出码 $modelExit，请检查开发库连接及表名。" }
}

function Test-GeneratedModels {
    $models = @(
        foreach ($module in $modules) {
            $folder = Join-Path $projectRoot "application/$module/rpc/internal/model"
            $files = @(Get-ChildItem -LiteralPath $folder -File -Filter '*_model_gen.go')
            if (-not $files.Count) { throw "$module 缺少可核对的生成 model。" }
            $files
        }
    )
    $tables = @($models | ForEach-Object { $_.Name.Substring(0, $_.Name.Length - '_model_gen.go'.Length) } | Sort-Object -Unique)
    $tempRoot = [IO.Path]::GetTempPath()
    $scratch = Join-Path $tempRoot ('gozero-model-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $scratch | Out-Null
    try {
        $outDir = Join-Path $scratch 'model'
        Invoke-ModelGeneration $outDir ($tables -join ',')
        $changed = @(
            foreach ($file in $models) {
                $generated = Join-Path $outDir $file.Name
                if (-not (Test-Path -LiteralPath $generated -PathType Leaf) -or
                    -not [IO.File]::ReadAllText($generated).Replace("`r`n", "`n").Equals(
                        [IO.File]::ReadAllText($file.FullName).Replace("`r`n", "`n"))) {
                    $file.FullName.Substring($projectRoot.Length + 1)
                }
            }
        )
        if ($changed.Count) { throw ("以下 model 未生成或与初始化库不一致，请运行 gen.ps1 model 核对：`n" + ($changed -join "`n")) }
        Write-Host "已核对 $($models.Count) 个 model，生成内容一致。"
    } finally {
        $resolved = [IO.Path]::GetFullPath($scratch)
        if (-not $resolved.StartsWith((Join-Path $tempRoot 'gozero-model-'), [StringComparison]::OrdinalIgnoreCase)) {
            throw '拒绝清理越界的 model 核对目录。'
        }
        Remove-Item -LiteralPath $resolved -Recurse -Force
    }
}

Push-Location -LiteralPath $projectRoot
try {
    # goctl 用库名生成标识符和 Redis 键，且 1.10.2 通过替换 DSN 末尾的库名访问 information_schema。
    if ($Command -in 'model', 'check-models' -and
        $Dsn -cnotmatch '\A(?:[^\r\n]+@)?(?:tcp|unix)\([^()\r\n]+\)/gozero_admin\z') {
        throw '请用 MODEL_DSN 或 -Dsn 指向按完整初始化 SQL 创建的隔离开发库 gozero_admin，使用 tcp 或 unix 且不带查询参数。'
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

            # goctl 跳过已有 main。以生成的 gRPC 注册函数和入口实际调用为准。
            & go run -mod=readonly ./test/rpc-registration $Name
            if ($LASTEXITCODE -ne 0) { throw "RPC 注册核对失败，请检查 $rpcDir/$Name.go 并重新生成。" }
        }
        'model' {
            if ($modules -notcontains $Name) { throw ('Usage: gen.ps1 model <module> <table>  (' + ($modules -join '|') + ')') }
            if (-not $Arg) { throw 'Usage: gen.ps1 model <module> <table>' }
            Invoke-ModelGeneration "application/$Name/rpc/internal/model" $Arg
        }
        'check-models' {
            Test-GeneratedModels
        }
        'swagger' {
            & goctl api swagger --api $apiFile --dir data/api/generated
            if ($LASTEXITCODE -ne 0) { throw 'goctl swagger generation failed.' }
        }
        default {
            Write-Host 'Usage: gen.ps1 <api|rpc|model|check-models|swagger> [args...]'
            exit 1
        }
    }
} finally {
    Pop-Location
}
