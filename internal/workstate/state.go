// Package workstate 定义工作目录业务服务的状态类型，供 worksvc 与 httpapi 共用
// （避免两者互相 import 形成循环）。
package workstate

// 工作目录业务服务状态值。
const (
	StateRunning             = "running"
	StatePortInUse           = "port_in_use"
	StatePortConflictWorkdir = "port_conflict_workdir"
	StateRestartRequired     = "restart_required"
	StateError               = "error"
)

// ServiceState 是一个已绑定工作目录的业务服务状态快照。
type ServiceState struct {
	Path           string `json:"path"`
	Name           string `json:"name"`
	ConfiguredPort int    `json:"configured_port"`
	EffectivePort  int    `json:"effective_port"`
	State          string `json:"state"`
	ErrorCode      string `json:"error_code"`
	ErrorDetail    string `json:"error_detail"`
	ConflictWith   string `json:"conflict_with"`
}
