@echo off
rem Збірка portable EXE для Windows (потрібен Go 1.24+). Результат: dist\
cd /d "%~dp0"
if not exist dist mkdir dist
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64
go build -trimpath -ldflags "-s -w" -o dist\LaptopCheck.exe . || exit /b 1
set GOARCH=arm64
go build -trimpath -ldflags "-s -w" -o dist\LaptopCheck-arm64.exe . || exit /b 1
echo Done: dist\LaptopCheck.exe
