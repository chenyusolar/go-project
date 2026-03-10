@echo off
start "" chrome.exe --remote-debugging-port=9222 --user-data-dir=C:\chrome-debug --window-position=960,0 --window-size=960,1080 "https://polymarket.com/event/btc-updown-5m-%timestamp%"
timeout /t 2 /nobreak >nul
powershell -ExecutionPolicy Bypass -File "%~dp0resize_windows.ps1"
chrome_remote.exe
