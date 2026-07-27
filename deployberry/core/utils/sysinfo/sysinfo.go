package sysinfo

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

var (
	prevTotalBusy uint64
	prevTotalTime uint64
	prevCPUsMu    sync.Mutex
)

func getCPUStats() (float64, int) {
	coresCount := runtime.NumCPU()

	file, err := os.Open("/proc/stat")
	if err != nil {
		return 0.0, coresCount
	}
	defer file.Close()

	var totalBusy, totalTime uint64
	found := false

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 5 {
			continue
		}
		if fields[0] == "cpu" {
			var user, nice, system, idle, iowait, irq, softirq, steal uint64
			user, _ = strconv.ParseUint(fields[1], 10, 64)
			nice, _ = strconv.ParseUint(fields[2], 10, 64)
			system, _ = strconv.ParseUint(fields[3], 10, 64)
			idle, _ = strconv.ParseUint(fields[4], 10, 64)
			if len(fields) > 5 {
				iowait, _ = strconv.ParseUint(fields[5], 10, 64)
			}
			if len(fields) > 6 {
				irq, _ = strconv.ParseUint(fields[6], 10, 64)
			}
			if len(fields) > 7 {
				softirq, _ = strconv.ParseUint(fields[7], 10, 64)
			}
			if len(fields) > 8 {
				steal, _ = strconv.ParseUint(fields[8], 10, 64)
			}

			totalBusy = user + nice + system + irq + softirq + steal
			totalTime = totalBusy + idle + iowait
			found = true
			break
		}
	}

	if !found {
		return 0.0, coresCount
	}

	prevCPUsMu.Lock()
	defer prevCPUsMu.Unlock()

	if prevTotalTime == 0 || totalTime <= prevTotalTime || totalBusy < prevTotalBusy {
		prevTotalBusy = totalBusy
		prevTotalTime = totalTime
		return 0.0, coresCount
	}

	deltaTotal := totalTime - prevTotalTime
	deltaBusy := totalBusy - prevTotalBusy

	var cpuPercent float64
	if deltaTotal > 0 {
		cpuPercent = (float64(deltaBusy) / float64(deltaTotal)) * 100.0
	}

	if cpuPercent > 100.0 {
		cpuPercent = 100.0
	} else if cpuPercent < 0.0 {
		cpuPercent = 0.0
	}

	prevTotalBusy = totalBusy
	prevTotalTime = totalTime

	return cpuPercent, coresCount
}

func getMemoryStats() (float64, uint64) {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0.0, 0
	}
	defer file.Close()

	var memTotal, memAvailable uint64
	var memFree, buffers, cached, sReclaimable uint64
	hasAvailable := false

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}

		switch key {
		case "MemTotal":
			memTotal = val
		case "MemAvailable":
			memAvailable = val
			hasAvailable = true
		case "MemFree":
			memFree = val
		case "Buffers":
			buffers = val
		case "Cached":
			cached = val
		case "SReclaimable":
			sReclaimable = val
		}
	}

	if memTotal == 0 {
		return 0.0, 0
	}

	if !hasAvailable {
		memAvailable = memFree + buffers + cached + sReclaimable
	}

	if memAvailable > memTotal {
		memAvailable = memTotal
	}

	used := memTotal - memAvailable
	usedPercent := (float64(used) / float64(memTotal)) * 100.0
	if usedPercent > 100.0 {
		usedPercent = 100.0
	} else if usedPercent < 0.0 {
		usedPercent = 0.0
	}

	totalMB := memTotal / 1024

	return usedPercent, totalMB
}

func getDiskStats() (float64, uint64) {
	var stat syscall.Statfs_t
	err := syscall.Statfs("/", &stat)
	if err != nil {
		return 0.0, 0
	}

	total := uint64(stat.Blocks) * uint64(stat.Bsize)
	avail := uint64(stat.Bavail) * uint64(stat.Bsize)

	if total == 0 {
		return 0.0, 0
	}

	used := total - avail
	usedPercent := (float64(used) / float64(total)) * 100.0
	if usedPercent > 100.0 {
		usedPercent = 100.0
	} else if usedPercent < 0.0 {
		usedPercent = 0.0
	}

	totalGB := total / (1024 * 1024 * 1024)

	return usedPercent, totalGB
}

func GetResourceUsage() map[string]interface{} {
	cpuPercent, cpuCores := getCPUStats()
	usedMem, totalMem := getMemoryStats()
	usedDisk, totalDisk := getDiskStats()

	return map[string]interface{}{
		"memory":       usedMem,
		"total_memory": totalMem,
		"cpu":          cpuPercent,
		"cpu_cores":    cpuCores,
		"disk_usage":   usedDisk,
		"disk_total":   totalDisk,
	}
}
