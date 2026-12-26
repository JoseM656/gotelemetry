package collector

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type TempSensor struct {
	Chip    string  `json:"chip"`
	Label   string  `json:"label,omitempty"`
	Celsius float64 `json:"celsius"`
}

type TempStats struct {
	CPU     []TempSensor `json:"cpu,omitempty"`
	GPU     []TempSensor `json:"gpu,omitempty"`
	Storage []TempSensor `json:"storage,omitempty"`
	Other   []TempSensor `json:"other,omitempty"`
}

type tempCategory int

const (
	tempCategoryOther tempCategory = iota
	tempCategoryCPU
	tempCategoryGPU
	tempCategoryStorage
)

type detectedTempSensor struct {
	chip     string
	label    string
	path     string
	category tempCategory
}

type TempReader struct {
	sensors     []detectedTempSensor
	nvidiaCards []string
}

// NewTempReader barre /sys/class/hwmon y tarjetas DRM/Nvidia una sola vez al
// iniciar, avisa por stderr lo que no encuentra y guarda las rutas válidas.
func NewTempReader() *TempReader {
	r := &TempReader{}

	r.scanHwmon()
	r.scanNvidiaGPUs()

	// Avisar si faltan categorías principales para que quede registro al arrancar
	hasCPU, hasGPU, hasStorage := false, len(r.nvidiaCards) > 0, false
	for _, s := range r.sensors {
		switch s.category {
		case tempCategoryCPU:
			hasCPU = true
		case tempCategoryGPU:
			hasGPU = true
		case tempCategoryStorage:
			hasStorage = true
		}
	}

	if !hasCPU {
		fmt.Fprintln(os.Stderr, "read temp: warning: no CPU sensors found in hwmon")
	}
	if !hasGPU {
		sources := detectExpectedGPUSources()
		if len(sources) > 0 {
			fmt.Fprintf(os.Stderr, "read temp: warning: no GPU sensors found (%s)\n", strings.Join(sources, ", "))
		} else {
			fmt.Fprintln(os.Stderr, "read temp: warning: no GPU sensors found")
		}
	}
	if !hasStorage {
		fmt.Fprintln(os.Stderr, "read temp: warning: no storage sensors found in hwmon")
	}

	return r
}

func detectExpectedGPUSources() []string {
	var sources []string
	seen := make(map[string]struct{})

	for _, card := range discoverDRMCards() {
		devicePath := filepath.Join("/sys/class/drm", card, "device")
		vendor := detectGPUVendor(devicePath)

		var label string
		switch vendor {
		case gpuVendorNvidia:
			label = "nvidia/nvidia-smi"
		case gpuVendorAMD:
			label = "amd/hwmon"
		case gpuVendorIntel:
			label = "intel/hwmon"
		default:
			continue
		}

		if _, ok := seen[label]; !ok {
			seen[label] = struct{}{}
			sources = append(sources, label)
		}
	}

	return sources
}

func (r *TempReader) scanHwmon() {
	dirs, err := filepath.Glob("/sys/class/hwmon/hwmon*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: listing %v\n", err)
		return
	}
	sort.Strings(dirs)

	for _, dir := range dirs {
		nameBytes, err := os.ReadFile(filepath.Join(dir, "name"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "read temp: error: name could not be read in %s: %v\n", dir, err)
			continue
		}
		chip := strings.TrimSpace(string(nameBytes))
		category := classifyHwmonChip(chip)

		inputs, err := filepath.Glob(filepath.Join(dir, "temp*_input"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "read temp: warning: error searching for temp*_input in %s: %v\n", dir, err)
			continue
		}
		sort.Strings(inputs)

		for _, inputPath := range inputs {
			// Verificar lectura inicial para descartar sensores rotos o sin permiso
			if _, err := readTempCelsius(inputPath); err != nil {
				fmt.Fprintf(os.Stderr, "read temp: warning: omitting %s (%s): %v\n", chip, inputPath, err)
				continue
			}

			label := readTempLabel(inputPath)
			r.sensors = append(r.sensors, detectedTempSensor{
				chip:     chip,
				label:    label,
				path:     inputPath,
				category: category,
			})
		}
	}
}

func (r *TempReader) scanNvidiaGPUs() {
	for _, card := range discoverDRMCards() {
		devicePath := filepath.Join("/sys/class/drm", card, "device")
		if detectGPUVendor(devicePath) == gpuVendorNvidia {
			r.nvidiaCards = append(r.nvidiaCards, card)
		}
	}
}

func classifyHwmonChip(chip string) tempCategory {
	switch chip {
	case "coretemp", "k10temp", "zenpower":
		return tempCategoryCPU
	case "amdgpu", "i915", "xe", "nouveau":
		return tempCategoryGPU
	case "nvme", "drivetemp":
		return tempCategoryStorage
	default:
		return tempCategoryOther
	}
}

func readTempLabel(inputPath string) string {
	labelPath := strings.TrimSuffix(inputPath, "_input") + "_label"
	data, err := os.ReadFile(labelPath)
	if err != nil {
		// Muchos sensores no exponen archivo _label; usamos el nombre base (ej. temp1)
		return strings.TrimSuffix(filepath.Base(inputPath), "_input")
	}
	return strings.TrimSpace(string(data))
}

func (r *TempReader) Read() (TempStats, error) {
	if len(r.sensors) == 0 && len(r.nvidiaCards) == 0 {
		return TempStats{}, ErrCapabilityUnavailable
	}

	var stats TempStats

	for _, s := range r.sensors {
		celsius, err := readTempCelsius(s.path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return TempStats{}, fmt.Errorf("read temp (%s/%s): %w", s.chip, s.label, err)
		}

		reading := TempSensor{
			Chip:    s.chip,
			Label:   s.label,
			Celsius: celsius,
		}

		switch s.category {
		case tempCategoryCPU:
			stats.CPU = append(stats.CPU, reading)
		case tempCategoryGPU:
			stats.GPU = append(stats.GPU, reading)
		case tempCategoryStorage:
			stats.Storage = append(stats.Storage, reading)
		default:
			stats.Other = append(stats.Other, reading)
		}
	}

	for _, card := range r.nvidiaCards {
		celsius, err := readNvidiaTempCelsius(card)
		if err != nil {
			return TempStats{}, fmt.Errorf("read temp (nvidia %s): %w", card, err)
		}
		stats.GPU = append(stats.GPU, TempSensor{
			Chip:    "nvidia",
			Label:   card,
			Celsius: celsius,
		})
	}

	if len(stats.CPU) == 0 && len(stats.GPU) == 0 && len(stats.Storage) == 0 && len(stats.Other) == 0 {
		return TempStats{}, ErrCapabilityUnavailable
	}

	return stats, nil
}

// readTempCelsius lee un archivo temp*_input de hwmon (miligrados C) y lo
// devuelve en grados Celsius. Usa ParseInt porque el kernel admite valores negativos.
func readTempCelsius(path string) (float64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	milliC, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0, err
	}
	return float64(milliC) / 1000.0, nil
}

func readNvidiaTempCelsius(card string) (float64, error) {
	idx := strings.TrimPrefix(card, "card")
	out, err := exec.Command(
		"nvidia-smi",
		"-i", idx,
		"--query-gpu=temperature.gpu",
		"--format=csv,noheader,nounits",
	).Output()
	if err != nil {
		return 0, err
	}
	c, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0, err
	}
	return c, nil
}
