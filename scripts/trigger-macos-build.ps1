# Trigger the macOS arm64 workflow on GitHub.
#
# Double-click build-macos.cmd at the repository root. The token is read
# from %USERPROFILE%\.git-credentials (the one Git already uses), or from
# GITHUB_TOKEN. The proxy comes from Git's github.com setting, so the same
# proxy that pushes the branch is used for the API call.
$ErrorActionPreference = "Stop"
$owner = "yangcore"
$repo = "Mayoi"
$workflow = "macos-arm64.yml"
$root = Split-Path -Parent $PSScriptRoot

$branch = (& git -C $root rev-parse --abbrev-ref HEAD 2>$null)
if (-not $branch) {
    $branch = "yc-add-self"
}
$branch = $branch.Trim()

$token = $env:GITHUB_TOKEN
if (-not $token) {
    $creds = Join-Path $env:USERPROFILE ".git-credentials"
    if (Test-Path $creds) {
        $line = Get-Content $creds |
            Where-Object { $_ -match "github\.com" } |
            Where-Object { $_ -match "^https://$([regex]::Escape($owner)):" } |
            Select-Object -First 1
        if ($line -and $line -match "^https://$([regex]::Escape($owner)):([^@]+)@github\.com") {
            $token = $Matches[1].Trim()
        }
    }
}
if (-not $token) {
    Write-Host "No GitHub token found."
    Write-Host "Put a token with repo and workflow scopes in $env:USERPROFILE\.git-credentials, or set GITHUB_TOKEN."
    exit 1
}

# The proxy Git uses for github.com, in the form curl takes.
$proxy = (& git config --get "http.https://github.com.proxy" 2>$null)
if ($proxy) {
    $proxy = $proxy.Trim()
    if ($proxy -like "socks5://*") {
        $proxy = "socks5h://" + $proxy.Substring("socks5://".Length)
    }
}

$body = @{ ref = $branch } | ConvertTo-Json -Compress
$tmp = [IO.Path]::GetTempFileName()
[IO.File]::WriteAllText($tmp, $body)
$url = "https://api.github.com/repos/$owner/$repo/actions/workflows/$workflow/dispatches"
$args = @(
    "-fsS", "--max-time", "30",
    "-X", "POST",
    "-H", "Authorization: Bearer $token",
    "-H", "Accept: application/vnd.github+json",
    "-H", "Content-Type: application/json",
    "--data-binary", "@$tmp",
    $url
)
if ($proxy) {
    $args = @("-x", $proxy) + $args
}
$out = & curl.exe @args 2>&1
$exit = $LASTEXITCODE
Remove-Item $tmp -ErrorAction SilentlyContinue

if ($exit -ne 0) {
    Write-Host "The GitHub API call failed (curl exit $exit): $out"
    Write-Host "Check that the token has repo and workflow scopes, and that the proxy is running."
    exit 1
}
Write-Host "Queued the macOS arm64 build for $branch."
Start-Process "https://github.com/$owner/$repo/actions/workflows/$workflow"
