@echo off
setlocal
chcp 65001 >nul
cd /d "%~dp0"

echo ============================================
echo  snmpdesk - Windows 一键编译
echo ============================================

where node >nul 2>nul || (echo [错误] 未找到 Node.js，请先安装 Node.js 22+ & exit /b 1)
where npm  >nul 2>nul || (echo [错误] 未找到 npm & exit /b 1)
where go   >nul 2>nul || (echo [错误] 未找到 Go，请先安装 Go 1.23+ & exit /b 1)

echo.
echo [1/5] 构建前端并复制桌面资源...
pushd frontend
if not exist node_modules (
  call npm install || (popd & echo [错误] npm install 失败 & exit /b 1)
)
call npm test || (popd & echo [错误] 前端测试失败 & exit /b 1)
call npm run build || (popd & echo [错误] 前端构建失败 & exit /b 1)
popd

echo.
echo [2/5] 重新生成 Windows 图标资源...
where rsrc >nul 2>nul
if errorlevel 1 (
  echo [跳过] 未安装 rsrc，沿用现有 cmd\desktop\rsrc_windows_amd64.syso
  echo        如需更新图标：go install github.com/akavel/rsrc@v0.10.2
) else (
  rsrc -ico build\icon.ico -o cmd\desktop\rsrc_windows_amd64.syso || (echo [错误] 生成图标资源失败 & exit /b 1)
)

echo.
echo [3/5] 运行 Go 测试...
go test ./... || (echo [错误] Go 测试失败 & exit /b 1)

echo.
echo [4/5] 编译 Windows 桌面端 snmpdesk-gui.exe...
go build -tags production -trimpath -ldflags "-s -w -H=windowsgui" -o snmpdesk-gui.exe ./cmd/desktop || (echo [错误] 桌面端编译失败 & exit /b 1)

echo.
echo [5/5] 编译 Windows Web 版 snmpdesk-web.exe...
go build -trimpath -ldflags "-s -w" -o snmpdesk-web.exe . || (echo [错误] Web 版编译失败 & exit /b 1)

echo.
echo ============================================
echo  编译完成：
echo    桌面端：%cd%\snmpdesk-gui.exe
echo    Web 版：%cd%\snmpdesk-web.exe
echo ============================================
exit /b 0
