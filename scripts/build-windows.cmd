@echo off
setlocal
pushd "%~dp0.." >nul
go run ./scripts/buildtool --os windows %*
set "EXITCODE=%ERRORLEVEL%"
popd >nul
exit /b %EXITCODE%
