package collector

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type CPUStats struct {
	User    uint64  `json:"user"`
	Nice    uint64  `json:"nice"`
	System  uint64  `json:"system"`
	Idle    uint64  `json:"idle"`
	Iowait  uint64  `json:"iowait"`
	IRQ     uint64  `json:"irq"`
	SoftIRQ uint64  `json:"soft_irq"`
	Steal   uint64  `json:"steal"`
	Load1M  float64 `json:"load_1m"`
	Load5M  float64 `json:"load_5m"`
	Load15M float64 `json:"load_15m"`
	FreqMHz *uint64 `json:"freq_mhz,omitempty"`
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
	freqMHz, err := readCPUFreqMHz()
	if err != nil {
		return CPUStats{}, err
	}

	return CPUStats{
		User:    vals[0],
		Nice:    vals[1],
		System:  vals[2],
		Idle:    vals[3],
		Iowait:  vals[4],
		IRQ:     vals[5],
		SoftIRQ: vals[6],
		Steal:   vals[7],
		Load1M:  load1,
		Load5M:  load5,
		Load15M: load15,
		FreqMHz: freqMHz,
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
func readCPUFreqMHz() (*uint64, error) {
	matches, err := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq")
	if err != nil {
		return nil, fmt.Errorf("read cpu freq: glob: %w", err)
	}
	if len(matches) == 0 {
		// Entorno sin cpufreq (ej. VM): no es error, se omite el campo.
		return nil, nil
	}

	var totalKHz, count uint64
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			// Un núcleo puede ponerse offline entre el Glob y el ReadFile
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read cpu freq (%s): %w", path, err)
		}

		khz, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("read cpu freq (%s): %w", path, err)
		}

		totalKHz += khz
		count++
	}

	if count == 0 {
		return nil, nil
	}

	avgMHz := (totalKHz / count) / 1000
	return &avgMHz, nil
}
