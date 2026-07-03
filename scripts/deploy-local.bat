@echo off
rem Deploy the NextReach app to local Docker Desktop:
rem   Postgres 16 container + app container (built from Dockerfile.vercel).
rem Idempotent - re-running replaces the app container and keeps the DB volume.
rem Usage: scripts\deploy-local.bat [--fresh]   (--fresh drops the DB volume too)

setlocal enabledelayedexpansion

set NETWORK=nextreach-net
set DB_CONTAINER=nextreach-db
set DB_VOLUME=nextreach-pgdata
set APP_CONTAINER=nextreach-app
set APP_IMAGE=nextreach-app:local

cd /d "%~dp0.."

rem Optional .env: KEY=value lines become environment variables (values win
rem over the defaults below; lines starting with # are ignored).
if exist .env (
    echo ^>^> Loading .env
    for /f "usebackq eol=# tokens=1,* delims==" %%A in (".env") do set "%%A=%%B"
)

if "%APP_PORT%"=="" set APP_PORT=8080
if "%POSTGRES_PASSWORD%"=="" set POSTGRES_PASSWORD=nextreach-local
if "%ADMIN_TOKEN%"=="" set ADMIN_TOKEN=dev-admin-token
set HEALTH_URL=http://localhost:%APP_PORT%/api/health

if "%~1"=="--fresh" (
    echo ^>^> --fresh: removing database volume
    docker rm -f %DB_CONTAINER% >nul 2>&1
    docker volume rm %DB_VOLUME% >nul 2>&1
)

echo ^>^> Building app image (%APP_IMAGE%)
docker build -f Dockerfile.vercel -t %APP_IMAGE% . || exit /b 1

echo ^>^> Ensuring network (%NETWORK%)
docker network inspect %NETWORK% >nul 2>&1 || docker network create %NETWORK% >nul

rem docker inspect instead of docker ps + findstr - findstr /x misses the
rem final unterminated line of piped output, recreating the DB every run
set DB_RUNNING=
for /f %%S in ('docker inspect -f "{{.State.Running}}" %DB_CONTAINER% 2^>nul') do set DB_RUNNING=%%S
if not "%DB_RUNNING%"=="true" (
    echo ^>^> Starting Postgres (%DB_CONTAINER%^)
    docker rm -f %DB_CONTAINER% >nul 2>&1
    docker run -d --name %DB_CONTAINER% --network %NETWORK% ^
        -e POSTGRES_PASSWORD=%POSTGRES_PASSWORD% ^
        -e POSTGRES_DB=nextreach ^
        -v %DB_VOLUME%:/var/lib/postgresql/data ^
        postgres:16-alpine >nul || exit /b 1
) else (
    echo ^>^> Postgres already running
)

echo ^>^> Starting app (%APP_CONTAINER%) on port %APP_PORT%
docker rm -f %APP_CONTAINER% >nul 2>&1

set EXTRA_ENV=
if not "%LLM_API_KEY%"=="" set EXTRA_ENV=!EXTRA_ENV! -e LLM_API_KEY=%LLM_API_KEY%
if not "%LLM_BASE_URL%"=="" set EXTRA_ENV=!EXTRA_ENV! -e LLM_BASE_URL=%LLM_BASE_URL%
if not "%LLM_MODEL%"=="" set EXTRA_ENV=!EXTRA_ENV! -e LLM_MODEL=%LLM_MODEL%
if not "%LLM_REASONING_FORMAT%"=="" set EXTRA_ENV=!EXTRA_ENV! -e LLM_REASONING_FORMAT=%LLM_REASONING_FORMAT%

docker run -d --name %APP_CONTAINER% --network %NETWORK% ^
    -p %APP_PORT%:8080 ^
    -e PORT=8080 ^
    -e DATABASE_URL=postgres://postgres:%POSTGRES_PASSWORD%@%DB_CONTAINER%:5432/nextreach?sslmode=disable ^
    -e ADMIN_TOKEN=%ADMIN_TOKEN% ^
    !EXTRA_ENV! ^
    %APP_IMAGE% >nul || exit /b 1

echo ^>^> Waiting for health
set /a ATTEMPT=0
:healthloop
curl -fsS %HEALTH_URL% >nul 2>&1
if not errorlevel 1 goto healthy
set /a ATTEMPT+=1
if %ATTEMPT% geq 30 goto unhealthy
rem ping instead of timeout - timeout /t needs an interactive stdin
ping -n 3 127.0.0.1 >nul
goto healthloop

:healthy
echo ^>^> Healthy: %HEALTH_URL%
echo ^>^> App:    http://localhost:%APP_PORT%
echo ^>^> Admin:  http://localhost:%APP_PORT%/admin  (token: %ADMIN_TOKEN%)
if "%LLM_API_KEY%"=="" echo ^>^> LLM_API_KEY unset - running with the keyless mock adapter
exit /b 0

:unhealthy
echo !! App did not become healthy - recent logs:
docker logs --tail 40 %APP_CONTAINER%
exit /b 1
