# 交叉编译 Linux 二进制到 docker/.build/。可传入 api admin-rpc 等目标，省略时构建全部。
param([Parameter(ValueFromRemainingArguments=$true)][string[]]$Target)
$ErrorActionPreference = 'Stop'
$backend = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)

$targets = [ordered]@{
  'api'        = './application/admin/api'
  'admin-rpc'  = './application/admin/rpc'
  'migrate'    = './pkg/cmd/migrate'
  'app-rpc'    = './application/app/rpc'
  'file-rpc'   = './application/file/rpc'
  'ai-rpc'     = './application/ai/rpc'
  'tenant-rpc' = './application/tenant/rpc'
}
foreach ($item in $Target) {
  if (-not $targets.Contains($item)) { throw "未知构建目标 $item，可选 $($targets.Keys -join ', ')" }
}
& (Join-Path $PSScriptRoot 'verify-network.ps1')
$out = Join-Path $backend 'docker/.build'
New-Item -ItemType Directory -Force $out | Out-Null
$oldOS, $oldArch, $oldCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
Push-Location $backend
try {
  $env:GOOS = 'linux'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
  foreach ($t in $targets.GetEnumerator()) {
    if ($Target -and $Target -notcontains $t.Key) { continue }
    Write-Host "build $($t.Key) ..."
    go build -mod=readonly -ldflags='-s -w' -o (Join-Path $out $t.Key) $t.Value
    if ($LASTEXITCODE -ne 0) { throw "go build $($t.Key) 失败" }
  }
} finally {
  Pop-Location
  $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldOS, $oldArch, $oldCGO
}
Write-Host "done -> docker/.build/"
