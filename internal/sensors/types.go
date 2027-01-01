package sensors

type Reading struct {
	GPUAvailable bool    `json:"gpuAvailable"`
	GPUTempC     int     `json:"gpuTempC"`
	GPUPowerW    float64 `json:"gpuPowerW"`
	GPUUtilPct   int     `json:"gpuUtilPct"`
	CPUAvailable bool    `json:"cpuAvailable"`
	CPUTempC     int     `json:"cpuTempC"`
	CPULoadPct   int     `json:"cpuLoadPct"`
}
