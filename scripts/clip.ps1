# Builds the Windows clipboard helper into bin/slipway-clip.exe (README "Clipboard helper").
Push-Location (Join-Path $PSScriptRoot '..')
$previous = $env:GOOS
$env:GOOS = 'windows'
try {
  go build -trimpath -ldflags '-H windowsgui' -o bin/slipway-clip.exe ./cmd/slipway-clip
  $code = $LASTEXITCODE
} finally {
  $env:GOOS = $previous
  Pop-Location
}
exit $code
