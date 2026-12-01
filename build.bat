@echo off
rem Builds dist\MiruroRPC-Portable.exe and dist\MiruroRPC-Setup.exe (Windows x64).
rem Needs Go 1.24+ (https://go.dev/dl/).
setlocal
cd /d "%~dp0"

pushd app

go run github.com/akavel/rsrc@latest -ico cmd/mirurorpc/icon.ico -manifest cmd/mirurorpc/app.manifest -arch amd64 -o cmd/mirurorpc/rsrc_windows_amd64.syso || goto :err
go run github.com/akavel/rsrc@latest -ico cmd/setup/icon.ico -manifest cmd/setup/setup.manifest -arch amd64 -o cmd/setup/rsrc_windows_amd64.syso || goto :err

if not exist ..\dist mkdir ..\dist
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64

go build -trimpath -ldflags "-s -w -H windowsgui" -o ..\dist\MiruroRPC-Portable.exe ./cmd/mirurorpc || goto :err

copy /y ..\dist\MiruroRPC-Portable.exe cmd\setup\MiruroRPC.exe >nul || goto :err
go build -trimpath -ldflags "-s -w -H windowsgui" -o ..\dist\MiruroRPC-Setup.exe ./cmd/setup || goto :err
del cmd\setup\MiruroRPC.exe || goto :err

popd
echo.
echo Built dist\MiruroRPC-Portable.exe and dist\MiruroRPC-Setup.exe
exit /b 0

:err
popd
echo BUILD FAILED
exit /b 1
