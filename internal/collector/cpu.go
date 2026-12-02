package collector

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

type CPUStats struct {
	User       uint64  `json:"user"`
	Nice       uint64  `json:"nice"`
	System     uint64  `json:"system"`
	Idle       uint64  `json:"idle"`
	Iowait     uint64  `json:"iowait"`
	IRQ        uint64  `json:"irq"`
	SoftIRQ    uint64  `json:"soft_irq"`
	Steal      uint64  `json:"steal"`
	Load1M     float64 `json:"load_1m"`
	Load5M     float64 `json:"load_5m"`
	Load15M    float64 `json:"load_15m"`
	Threads    uint64  `json:"threads"`
	FreqMHz    *uint64 `json:"freq_mhz,omitempty"`
	MaxFreqMHz *uint64 `json:"max_freq_mhz,omitempty"`
}

func ReadCPU() (CPUStats, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return CPUStats{}, fmt.Errorf("read cpu: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	if !scanner.Scan() {
		return CPUStats{}, fmt.Errorf("read cpu: /proc/stat empty")
	}

	fields := strings.Fields(scanner.Text())
	if len(fields) < 9 || fields[0] != "cpu" {
		return CPUStats{}, fmt.Errorf("read cpu: unexpected format in /proc/stat")
	}

	var vals [8]uint64
	for i := 0; i < 8; i++ {
		v, err := strconv.ParseUint(fields[i+1], 10, 64)
		if err != nil {
			return CPUStats{}, fmt.Errorf("read cpu: parsing field %d: %w", i, err)
		}
		vals[i] = v
	}

	load1, load5, load15, err := readLoadAvg()
	if err != nil {
		return CPUStats{}, err
	}

	// Si cpufreq no existe (ej. en una VM), devuelve 0 y se omite sin romper el colector.
	freqMHz, maxFreqMHz, err := readCPUFreqsMHz()
	if err != nil {
		return CPUStats{}, err
	}

	return CPUStats{
		User:       vals[0],
		Nice:       vals[1],
		System:     vals[2],
		Idle:       vals[3],
		Iowait:     vals[4],
		IRQ:        vals[5],
		SoftIRQ:    vals[6],
		Steal:      vals[7],
		Load1M:     load1,
		Load5M:     load5,
		Load15M:    load15,
		Threads:    uint64(runtime.NumCPU()),
		FreqMHz:    freqMHz,
		MaxFreqMHz: maxFreqMHz,
	}, nil
}

func readLoadAvg() (float64, float64, float64, error) {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0, 0, fmt.Errorf("read cpu loadavg: %w", err)
	}

	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return 0, 0, 0, fmt.Errorf("read cpu loadavg: unexpected format")
	}

	l1, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("read cpu loadavg (1m): %w", err)
	}
	l5, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("read cpu loadavg (5m): %w", err)
	}
	l15, err := strconv.ParseFloat(fields[2], 64)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("read cpu loadavg (15m): %w", err)
	}

	return l1, l5, l15, nil
}

// readCPUFreqMHz promedia scaling_cur_freq (en kHz) de todos los hilos activos
// y lo devuelve en MHz.
func readCPUFreqsMHz() (curMHz *uint64, maxMHz *uint64, err error) {
	curMatches, err := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq")
	if err != nil {
		return nil, nil, fmt.Errorf("read cpu cur freq: glob: %w", err)
	}
	if len(curMatches) == 0 {
		return nil, nil, nil
	}

	var totalKHz, count uint64
	for _, path := range curMatches {
		val, err := readSysfsUint64Optional(path)
		if err != nil {
			return nil, nil, fmt.Errorf("read cpu cur freq (%s): %w", path, err)
		}
		if val == nil {
			continue
		}
		totalKHz += *val
		count++
	}
	if count > 0 {
		avg := (totalKHz / count) / 1000
		curMHz = &avg
	}

	maxMatches, err := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/cpuinfo_max_freq")
	if err != nil {
		return nil, nil, fmt.Errorf("read cpu max freq: glob: %w", err)
	}

	var peakKHz uint64
	for _, path := range maxMatches {
		val, err := readSysfsUint64Optional(path)
		if err != nil {
			return nil, nil, fmt.Errorf("read cpu max freq (%s): %w", path, err)
		}
		if val != nil && *val > peakKHz {
			peakKHz = *val
		}
	}
	if peakKHz > 0 {
		peak := peakKHz / 1000
		maxMHz = &peak
	}

	return curMHz, maxMHz, nil
}
