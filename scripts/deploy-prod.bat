@echo off
rem Deploy the NextReach app to Vercel production:
rem   run the test suite (unit + frontend build, plus integration when Docker is up),
rem   then `vercel deploy --prod`, then verify /api/health on the live URL.
rem Requires the linked project (.vercel\project.json) and a logged-in Vercel CLI
rem (`vercel login`); falls back to npx when the CLI is not installed.
rem Usage: scripts\deploy-prod.bat [--skip-tests]
setlocal

cd /d "%~dp0.."

if not defined PROD_URL set "PROD_URL=https://nextreach-case.vercel.app"
set HEALTH_ATTEMPTS=30

set "VERCEL=vercel"
where vercel >nul 2>&1
if errorlevel 1 (
    echo ^>^> Vercel CLI not found - using npx ^(install with: npm i -g vercel^)
    set "VERCEL=npx --yes vercel"
)

if "%~1"=="--skip-tests" (
    echo ^>^> --skip-tests: deploying without running the test suite
    goto deploy
)

call scripts\test.bat || goto failed
docker info >nul 2>&1
if errorlevel 1 (
    echo ^>^> Docker not running - skipping the integration suite
) else (
    call scripts\test.bat --integration || goto failed
)

:deploy
set DIRTY=
for /f "delims=" %%s in ('git status --porcelain') do set DIRTY=1
if defined DIRTY echo ^>^> WARNING: uncommitted changes in the working tree will be deployed

echo ^>^> Deploying to Vercel production
rem The CLI prints progress to stderr and the deployment URL to stdout;
rem the loop keeps the last stdout line.
set DEPLOY_URL=
for /f "delims=" %%u in ('%VERCEL% deploy --prod --yes') do set "DEPLOY_URL=%%u"
if not defined DEPLOY_URL (
    echo !! Vercel deploy did not return a deployment URL
    goto failed
)
echo ^>^> Deployment created: %DEPLOY_URL%

echo ^>^> Waiting for health at %PROD_URL%/api/health
set HEALTH_TRIES=0
:waithealth
curl -fsS "%PROD_URL%/api/health" >nul 2>&1
if not errorlevel 1 goto healthy
set /a HEALTH_TRIES+=1
if %HEALTH_TRIES% GEQ %HEALTH_ATTEMPTS% (
    echo !! Production did not become healthy - inspect with: vercel logs %DEPLOY_URL%
    goto failed
)
ping -n 3 127.0.0.1 >nul
goto waithealth

:healthy
echo ^>^> Healthy: %PROD_URL%
echo ^>^> Admin:   %PROD_URL%/admin
exit /b 0

:failed
echo !! Production deploy failed
exit /b 1
