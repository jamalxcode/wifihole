@echo off
rem Double-click on a Windows PC, in the unzipped folder. Installs nothing and leaves the app and its keys alone.
cd /d "%~dp0"
echo Testing Wifihole on this PC. It takes about a minute.
echo If the firewall asks, Cancel is fine. When Windows Hello asks, use it once.
set WIFIHOLE_ASK=1
set BAD=0
(ver & echo.) > result.txt
for %%t in (engine update window) do call :one %%t
echo.
if %BAD%==0 (echo ALL PASSED) else (echo SOMETHING FAILED)
if %BAD%==0 (echo ALL PASSED>> result.txt) else (echo SOMETHING FAILED>> result.txt)
echo The details are in result.txt. Send that file back.
pause
exit /b
:one
echo   %1...
"%1.test.exe" -test.v -test.timeout 5m "-test.skip=TestSameVersionEverywhere|TestLoginAndMenu" >> result.txt 2>&1
if errorlevel 1 (set BAD=1& echo     FAILED) else (echo     passed)
exit /b
