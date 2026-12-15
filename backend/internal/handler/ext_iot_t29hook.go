package handler

// 主线程合入 T29-I6 后接上 T29-I7 的告警阈值钩子：最新值质量判定读取台账中维护的阈值。
func init() {
	t29i7AlarmLimitHook = t29i6AlarmLimit
}
