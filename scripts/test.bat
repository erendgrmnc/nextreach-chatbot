@echo off
rem Run the full test suite: Go unit tests + frontend typecheck/build.
rem Usage: scripts\test.bat [--backend|--frontend]
setlocal

cd /d "%~dp0.."

rem Go may not be on PATH (CLAUDE.md: default install location).
where go >nul 2>&1
if errorlevel 1 set "PATH=%PATH%;C:\Program Files\Go\bin"

set MODE=%~1
if "%MODE%"=="" set MODE=all

if "%MODE%"=="--frontend" goto frontend

echo ^>^> Backend: go vet + go test ./...
go vet ./... || goto failed
go test ./... -count=1 || goto failed
if "%MODE%"=="--backend" goto passed

:frontend
echo ^>^> Frontend: typecheck + production build
cd frontend
if not exist node_modules (
    echo ^>^> node_modules missing - running npm install
    call npm install --no-fund --no-audit || goto failedcd
)
call npm run build || goto failedcd
cd ..

:passed
echo ^>^> All checks passed
exit /b 0

:failedcd
cd ..
:failed
echo !! Test suite failed
exit /b 1
