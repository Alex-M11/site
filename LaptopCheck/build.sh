#!/bin/sh
# Збірка portable EXE для Windows (потрібен Go 1.24+). Результат: dist/
set -e
cd "$(dirname "$0")"
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/LaptopCheck.exe .
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/LaptopCheck-arm64.exe .
echo "Готово: dist/LaptopCheck.exe, dist/LaptopCheck-arm64.exe"
