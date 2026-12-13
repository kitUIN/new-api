package operation_setting

import "github.com/QuantumNous/new-api/setting/config"

type QuotaSetting struct {
	TrafficFreeMiB            int     `json:"traffic_free_mib"`
	TrafficUSDPerMiB          float64 `json:"traffic_usd_per_mib"`
	EnableFreeModelPreConsume bool    `json:"enable_free_model_pre_consume"` // 是否对免费模型启用预消耗
}

// 默认配置
var quotaSetting = QuotaSetting{
	TrafficFreeMiB:            15,
	EnableFreeModelPreConsume: true,
}

func init() {
	// 注册到全局配置管理器
	config.GlobalConfig.Register("quota_setting", &quotaSetting)
}

func GetQuotaSetting() *QuotaSetting {
	return &quotaSetting
}
