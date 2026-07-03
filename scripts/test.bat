@echo off
rem Run the full test suite: Go unit tests + frontend typecheck/build.
rem Usage: scripts\test.bat [--backend|--frontend|--integration]
rem   --integration provisions an ephemeral Postgres container and runs the
rem   go test -tags integration suite against it (always cleaned up).
setlocal

cd /d "%~dp0.."

rem Go may not be on PATH (CLAUDE.md: default install location).
where go >nul 2>&1
if errorlevel 1 set "PATH=%PATH%;C:\Program Files\Go\bin"

set MODE=%~1
if "%MODE%"=="" set MODE=all

set TESTDB_CONTAINER=nextreach-testdb
set TESTDB_PORT=54329
set "TESTDB_URL=postgres://postgres:test@localhost:%TESTDB_PORT%/nextreach_test?sslmode=disable"

if "%MODE%"=="--frontend" goto frontend
if "%MODE%"=="--integration" goto integration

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

:integration
echo ^>^> Integration: ephemeral Postgres + go test -tags integration
rem A leftover container from an aborted run would collide on name/port.
docker rm -f %TESTDB_CONTAINER% >nul 2>&1
docker run -d --rm --name %TESTDB_CONTAINER% -e POSTGRES_PASSWORD=test -e POSTGRES_DB=nextreach_test -p %TESTDB_PORT%:5432 postgres:16-alpine >nul || goto failed

set READY_TRIES=0
:waitdb
rem -h 127.0.0.1 skips initdb's socket-only bootstrap server, so readiness
rem means the real server is accepting TCP connections.
docker exec %TESTDB_CONTAINER% pg_isready -h 127.0.0.1 -U postgres -d nextreach_test >nul 2>&1
if not errorlevel 1 goto dbready
set /a READY_TRIES+=1
if %READY_TRIES% GEQ 30 (
    echo !! test database never became ready
    goto integrationfailed
)
ping -n 2 127.0.0.1 >nul
goto waitdb

:dbready
set "TEST_DATABASE_URL=%TESTDB_URL%"
go test -tags integration -count=1 ./internal/integration/...
set TEST_RC=%ERRORLEVEL%
docker rm -f %TESTDB_CONTAINER% >nul 2>&1
if not "%TEST_RC%"=="0" goto failed
echo ^>^> All checks passed
exit /b 0

:integrationfailed
docker rm -f %TESTDB_CONTAINER% >nul 2>&1
goto failed

:failedcd
cd ..
:failed
echo !! Test suite failed
exit /b 1
