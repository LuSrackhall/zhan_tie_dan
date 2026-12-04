//go:build !darwin && !windows

package desktop

import "os/exec"

// openCmd 构造「用系统默认程序打开文件」的命令；测试可替换。
var openCmd = func(path string) *exec.Cmd {
	return exec.Command("xdg-open", path)
}

func openWithDefaultApp(path string) error {
	cmd := openCmd(path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
