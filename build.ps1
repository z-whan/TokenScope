# Windows build and cross-compilation. All downloaded tools are project-local.
[CmdletBinding()]
param([switch]$FetchTools,[switch]$SkipMac,[switch]$UITest)
$ErrorActionPreference='Stop'
Set-StrictMode -Version Latest
Set-Location -LiteralPath $PSScriptRoot
$cache=Join-Path $PSScriptRoot '.work'
New-Item -Path $cache -ItemType Directory -Force | Out-Null
$env:GOPATH=Join-Path $cache 'deps'
$env:GOCACHE=Join-Path $cache 'build'
$env:GOTMPDIR=$cache
$env:GOTOOLCHAIN='local'
$env:CGO_ENABLED='0'
$env:PATH=(Join-Path $cache 'go\bin')+';'+(Join-Path $cache 'deps\bin')+';'+$env:PATH
function Confirm-ToolResult([string]$Step) {
    if($LASTEXITCODE -ne 0){throw "$Step failed ($LASTEXITCODE)"}
}
if(Get-Command node.exe -ErrorAction SilentlyContinue){
    foreach($source in Get-ChildItem -File -Path (Join-Path $PSScriptRoot 'ui') -Filter '*.js'){
        node.exe --check $source.FullName
        Confirm-ToolResult $source.Name
    }
}
if($FetchTools -and !(Test-Path (Join-Path $cache 'go\bin\go.exe'))){
    $file=Join-Path $cache 'go.zip'
    Invoke-WebRequest -Uri 'https://go.dev/dl/go1.27.5.windows-amd64.zip' -OutFile $file
    if((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne 'd32fac0b088b92c35df5c230fd5e8a71f3b68c5196c5c53dd349cbcb989e1847'){
        throw 'Go archive checksum mismatch'
    }
    tar.exe -xf $file -C $cache
    Confirm-ToolResult 'Go unpack'
}
if(!(Get-Command go.exe -ErrorAction SilentlyContinue)){throw 'Install Go 1.27.5 or pass -FetchTools to download it for this project.'}
if(!(Get-Command go-winres.exe -ErrorAction SilentlyContinue)){
    go install github.com/tc-hib/go-winres@v0.3.3
    Confirm-ToolResult 'go-winres'
}
$env:GOOS='windows'
$env:GOARCH='amd64'
go-winres.exe make --arch amd64
Confirm-ToolResult 'Resources'
go mod download
Confirm-ToolResult 'Modules'
go mod verify
Confirm-ToolResult 'Verify modules'
go test -count=1 .
Confirm-ToolResult 'Tests'
go vet .
Confirm-ToolResult 'Vet'
go build -trimpath -ldflags='-s -w -H=windowsgui' -o TokenScope.exe .
Confirm-ToolResult 'Windows build'
if($UITest){
    node tests\dashboard.cjs TokenScope.exe
    Confirm-ToolResult 'Dashboard tests'
}
if(!$SkipMac){
    $env:GOOS='darwin'
    foreach($arch in @('amd64','arm64')){
        $env:GOARCH=$arch
        go vet .
        Confirm-ToolResult "Mac vet $arch"
        go build -trimpath -ldflags='-s -w' -o (Join-Path $cache "mac-$arch") .
        Confirm-ToolResult "Mac build $arch"
    }
    $env:GOOS='windows'
    $env:GOARCH='amd64'
    python tools\package.py
    Confirm-ToolResult 'Distribution'
}
