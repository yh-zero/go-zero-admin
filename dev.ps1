# 后端开发工具统一从 Go 模块目录运行，输出路径相对调用目录。
if (-not (Get-Command go -CommandType Application -ErrorAction SilentlyContinue)) {
    Write-Error '开发工具需要 go-zero-admin/go.mod 指定的 Go 版本。免编译运行请参考 README。'
    exit 1
}
# PowerShell 将未加引号的 1,2,4 解析为数组，传给原生命令前还原为一个参数。
if ($args[0] -eq 'bench') {
    for ($i = 1; $i -lt $args.Count; $i++) {
        if ($args[$i - 1] -eq '--concurrency' -and $args[$i] -is [array]) {
            $args[$i] = $args[$i] -join ','
        }
    }
}
$previous = $env:GOZERO_DEV_CALLER
try {
    $env:GOZERO_DEV_CALLER = (Get-Location).ProviderPath
    & go -C (Join-Path $PSScriptRoot 'go-zero-admin') run -mod=readonly ./pkg/cmd/dev @args
    exit $LASTEXITCODE
} finally {
    $env:GOZERO_DEV_CALLER = $previous
}
