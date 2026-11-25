//go:build !linux && !windows

package netproxy

// detectSystem 在不支持的平台返回空结果，自动模式继续回退环境变量。
func detectSystem() SystemProxy {
	return SystemProxy{}
}
