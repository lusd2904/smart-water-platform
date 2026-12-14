package handler

import "sync"

var shutdownRegistry = struct {
	sync.Mutex
	callbacks []func()
}{}

// RegisterShutdown 注册优雅停机时执行的清理回调。
func RegisterShutdown(fn func()) {
	if fn == nil {
		return
	}
	shutdownRegistry.Lock()
	shutdownRegistry.callbacks = append(shutdownRegistry.callbacks, fn)
	shutdownRegistry.Unlock()
}

// ShutdownAll 执行并清空已注册的停机回调。
func ShutdownAll() {
	shutdownRegistry.Lock()
	callbacks := shutdownRegistry.callbacks
	shutdownRegistry.callbacks = nil
	shutdownRegistry.Unlock()
	for i := len(callbacks) - 1; i >= 0; i-- {
		callbacks[i]()
	}
}
