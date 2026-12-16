// Package instance 提供按数据目录的稳定实例 ID 与占用探测（旧版按目录单实例用途，仅保留测试）。
//
// Wails 的 SingleInstanceOptions.UniqueID 用这里的 UniqueID；InUse 只用于
// 「更换数据目录」时提前提示目标目录正被另一实例占用，不替代 Wails 锁。
package instance

import (
	"path/filepath"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
)

const (
	// UniqueIDPrefix 是 Wails 单实例唯一 ID 的固定前缀。
	UniqueIDPrefix = "com.lusrackhall.zhantiedan.instance."
	// LockFileName 是数据目录下的实例占用探针文件名。
	LockFileName = ".zhan-tie-dan.instance.lock"
)

// UniqueID 返回数据目录单实例的唯一 ID：
// "com.lusrackhall.zhantiedan.instance." + config.DataDirFingerprint(dataDir)。
func UniqueID(dataDir string) string {
	return UniqueIDPrefix + config.DataDirFingerprint(dataDir)
}

// LockPath 返回数据目录下的实例锁文件路径。
func LockPath(dataDir string) string {
	return filepath.Join(dataDir, LockFileName)
}

// InUse 报告 dataDir 是否正被另一个实例占用：尝试对
// <dataDir>/.zhan-tie-dan.instance.lock 做非阻塞排他文件锁，拿不到=有实例；
// 拿到后立即释放探针锁并返回 false。目录或锁文件不存在时返回 false。
func InUse(dataDir string) bool {
	return inUse(dataDir)
}

// Acquire 尝试在当前进程持有一份 dataDir 的实例锁，返回释放函数。
// 被其它实例占用时返回错误。与 Wails 的 SingleInstance 锁各司其职：
// 这把文件锁供 InUse 的「更换数据目录」提示使用。
func Acquire(dataDir string) (release func(), err error) {
	return acquire(dataDir)
}
