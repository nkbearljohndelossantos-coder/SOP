@echo off
title NKB SOP Management & E-Signature System (Go)
cd /d "%~dp0"
if not exist nkb-sop-server.exe (
    echo Building NKB SOP Server...
    go build -o nkb-sop-server.exe ./cmd/server
)
echo Starting NKB SOP Server on http://localhost:8090 ...
nkb-sop-server.exe
pause
