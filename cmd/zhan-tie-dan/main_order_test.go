package main

import (
	"os"
	"strings"
	"testing"
)

// TestRunDesktopApplicationNewBeforeServices 锁定 F-1：application.New（含
// Wails SingleInstance 锁）必须先于 worksvc.NewManager/StartAll 与
// startControlShell——否则第二实例会在拿到锁前产生 app.OpenDir 等副作用。
func TestRunDesktopApplicationNewBeforeServices(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	appNew := strings.Index(src, "application.New(application.Options{")
	newManager := strings.Index(src, "worksvc.NewManager()")
	startAll := strings.Index(src, "manager.StartAll()")
	controlShell := strings.Index(src, "startControlShell(manager)")
	if appNew < 0 || newManager < 0 || startAll < 0 || controlShell < 0 {
		t.Fatalf("main.go 缺少期望调用：appNew=%d newManager=%d startAll=%d controlShell=%d", appNew, newManager, startAll, controlShell)
	}
	if appNew > newManager || appNew > startAll || appNew > controlShell {
		t.Fatalf("application.New must run before worksvc.NewManager/StartAll/startControlShell: appNew=%d newManager=%d startAll=%d controlShell=%d", appNew, newManager, startAll, controlShell)
	}
}
