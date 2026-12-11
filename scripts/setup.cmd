@echo off
rem Starts scripts\setup.ps1; works when script execution is disabled for this user. See SETUP.md.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0setup.ps1" %*
