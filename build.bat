@echo off
rem Builds dist\MiruroRPC-Portable.exe and dist\MiruroRPC-Setup.exe (Windows x64).
rem Needs Go 1.24+ (https://go.dev/dl/).
setlocal
cd /d "%~dp0"

rem VERSION is stamped into both exes; it must match the GitHub release tag
rem (without the "v"), otherwise the app's updater will offer it as a new one.
rem UPDATE_REPO is the "owner/name" of the GitHub repo whose Releases are the
rem update feed. It MUST point at the repo that publishes these exes - a fork
rem must not update itself with the upstream's releases. Empty disables the
rem updater ("Check for updates..." explains how to enable it).
set VERSION=1.2.5
set UPDATE_REPO=TheBlissless/Miruru-Rich-Presence-Unofficial

set LDFLAGS=-s -w -H windowsgui -X main.appVersion=%VERSION% -X main.setupVersion=%VERSION%
if not "%UPDATE_REPO%"=="" set LDFLAGS=%LDFLAGS% -X main.updateRepo=%UPDATE_REPO%

pushd app

rem The extension manifest's version must equal VERSION (the app's updater
rem compares the release tag with the extension's manifest version).
set MV=
for /f "usebackq delims=" %%v in (`powershell -NoProfile -Command "(Get-Content ..\miruro-rpc-extension\manifest.json | ConvertFrom-Json).version"`) do set MV=%%v
if not "%MV%"=="%VERSION%" (
  echo ERROR: extension manifest version is "%MV%" but VERSION is %VERSION%.
  echo        Bump miruro-rpc-extension\manifest.json together with VERSION.
  goto :err
)

go run github.com/akavel/rsrc@latest -ico cmd/mirurorpc/icon.ico -manifest cmd/mirurorpc/app.manifest -arch amd64 -o cmd/mirurorpc/rsrc_windows_amd64.syso || goto :err
go run github.com/akavel/rsrc@latest -ico cmd/setup/icon.ico -manifest cmd/setup/setup.manifest -arch amd64 -o cmd/setup/rsrc_windows_amd64.syso || goto :err

if not exist ..\dist mkdir ..\dist
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64

go build -trimpath -ldflags "%LDFLAGS%" -o ..\dist\MiruroRPC-Portable.exe ./cmd/mirurorpc || goto :err

copy /y ..\dist\MiruroRPC-Portable.exe cmd\setup\MiruroRPC.exe >nul || goto :err
go build -trimpath -ldflags "%LDFLAGS%" -o ..\dist\MiruroRPC-Setup.exe ./cmd/setup || goto :err
del cmd\setup\MiruroRPC.exe || goto :err

popd
echo.
echo Built dist\MiruroRPC-Portable.exe and dist\MiruroRPC-Setup.exe
exit /b 0

:err
popd
echo BUILD FAILED
exit /b 1
