//go:build windows

package desktop

import "os/exec"

// openCmd 构造「用系统默认程序打开文件」的命令；测试可替换。
// rundll32 url.dll,FileProtocolHandler 与 Wails 打开外部文件的实现一致，
// 会按 .pdf 关联调用系统默认 PDF 程序。
var openCmd = func(path string) *exec.Cmd {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
}

func openWithDefaultApp(path string) error {
	cmd := openCmd(path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
