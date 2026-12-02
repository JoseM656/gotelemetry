package collector

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

type GPUStats struct {
	Card           string  `json:"card"`
	Vendor         string  `json:"vendor"`
	UsagePercent   *uint64 `json:"usage_percent,omitempty"`
	BusyNs         *uint64 `json:"busy_ns,omitempty"`
	FreqMHz        *uint64 `json:"freq_mhz,omitempty"`
	MaxFreqMHz     *uint64 `json:"max_freq_mhz,omitempty"`
	VRAMUsedBytes  *uint64 `json:"vram_used_bytes,omitempty"`
	VRAMTotalBytes *uint64 `json:"vram_total_bytes,omitempty"`
}

type gpuVendor int

const (
	gpuVendorNone gpuVendor = iota
	gpuVendorAMD
	gpuVendorIntel
	gpuVendorNvidia
)

type detectedGPU struct {
	card       string
	devicePath string
	vendor     gpuVendor
	perfFd     int // descriptor persistente para contadores i915
}

type GPUReader struct {
	gpus []detectedGPU
}

// NewGPUReader resuelve las tarjetas (explícitas o auto-detectadas) y su
// fabricante una sola vez al iniciar el colector.
func NewGPUReader(configuredCards []string) *GPUReader {
	cards := configuredCards
	if len(cards) == 0 {
		cards = discoverDRMCards()
	}

	var gpus []detectedGPU
	for _, card := range cards {
		if card == "" {
			continue
		}
		devicePath := filepath.Join("/sys/class/drm", card, "device")
		vendor := detectGPUVendor(devicePath)
		if vendor == gpuVendorNone {
			continue
		}

		gpu := detectedGPU{
			card:       card,
			devicePath: devicePath,
			vendor:     vendor,
			perfFd:     -1,
		}

		if vendor == gpuVendorIntel {
			fd, err := openIntelPerfCounter()
			if err != nil {
				// Sin permisos (CAP_PERFMON) o sin soporte: se omite esta tarjeta
				continue
			}
			gpu.perfFd = fd
		}

		gpus = append(gpus, gpu)
	}

	return &GPUReader{gpus: gpus}
}

// discoverDRMCards busca /sys/class/drm/card0, card1, etc., ignorando
// conectores como card1-eDP-1 o card0-HDMI-A-1.
func discoverDRMCards() []string {
	matches, err := filepath.Glob("/sys/class/drm/card*")
	if err != nil {
		return nil
	}

	var cards []string
	for _, path := range matches {
		name := filepath.Base(path)
		suffix := strings.TrimPrefix(name, "card")
		if suffix == "" {
			continue
		}
		if _, err := strconv.Atoi(suffix); err == nil {
			cards = append(cards, name)
		}
	}
	sort.Strings(cards)
	return cards
}

func detectGPUVendor(devicePath string) gpuVendor {
	data, err := os.ReadFile(filepath.Join(devicePath, "vendor"))
	if err != nil {
		return gpuVendorNone
	}

	switch strings.TrimSpace(string(data)) {
	case "0x1002":
		return gpuVendorAMD
	case "0x8086":
		return gpuVendorIntel
	case "0x10de":
		if _, err := exec.LookPath("nvidia-smi"); err == nil {
			return gpuVendorNvidia
		}
		return gpuVendorNone
	default:
		return gpuVendorNone
	}
}

func (r *GPUReader) Read() ([]GPUStats, error) {
	if len(r.gpus) == 0 {
		return nil, ErrCapabilityUnavailable
	}

	var results []GPUStats
	for _, gpu := range r.gpus {
		var (
			stats GPUStats
			err   error
		)

		switch gpu.vendor {
		case gpuVendorAMD:
			stats, err = readAMDGPU(gpu.card, gpu.devicePath)
		case gpuVendorIntel:
			stats, err = readIntelGPU(gpu.card, gpu.perfFd)
		case gpuVendorNvidia:
			stats, err = readNvidiaGPU(gpu.card)
		default:
			continue
		}

		if err != nil {
			if errors.Is(err, ErrCapabilityUnavailable) {
				continue
			}
			return nil, fmt.Errorf("%s: %w", gpu.card, err)
		}

		results = append(results, stats)
	}

	if len(results) == 0 {
		return nil, ErrCapabilityUnavailable
	}

	return results, nil
}

// === AMD ===

func readAMDGPU(card, devicePath string) (GPUStats, error) {
	busy, err := readSysfsUint64Required(filepath.Join(devicePath, "gpu_busy_percent"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return GPUStats{}, ErrCapabilityUnavailable
		}
		return GPUStats{}, fmt.Errorf("read gpu (amd): %w", err)
	}

	freqMHz, maxFreqMHz, err := readAMDFreqsMHz(devicePath)
	if err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (amd): %w", err)
	}

	vramUsed, err := readSysfsUint64Optional(filepath.Join(devicePath, "mem_info_vram_used"))
	if err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (amd vram used): %w", err)
	}

	vramTotal, err := readSysfsUint64Optional(filepath.Join(devicePath, "mem_info_vram_total"))
	if err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (amd vram total): %w", err)
	}

	return GPUStats{
		Card:           card,
		Vendor:         "amd",
		UsagePercent:   &busy,
		FreqMHz:        freqMHz,
		MaxFreqMHz:     maxFreqMHz,
		VRAMUsedBytes:  vramUsed,
		VRAMTotalBytes: vramTotal,
	}, nil
}

func readAMDFreqsMHz(devicePath string) (curMHz *uint64, maxMHz *uint64, err error) {
	matches, err := filepath.Glob(filepath.Join(devicePath, "hwmon", "hwmon*", "freq1_input"))
	if err != nil {
		return nil, nil, fmt.Errorf("glob freq: %w", err)
	}
	if len(matches) == 0 {
		return nil, nil, nil
	}

	hwmonDir := filepath.Dir(matches[0])

	if hz, err := readSysfsUint64Optional(filepath.Join(hwmonDir, "freq1_input")); err != nil {
		return nil, nil, err
	} else if hz != nil {
		v := *hz / 1_000_000
		curMHz = &v
	}

	if maxHz, err := readSysfsUint64Optional(filepath.Join(hwmonDir, "freq1_max")); err != nil {
		return nil, nil, err
	} else if maxHz != nil {
		v := *maxHz / 1_000_000
		maxMHz = &v
	}

	return curMHz, maxMHz, nil
}

// === Intel ===

func openIntelPerfCounter() (int, error) {
	pmuTypeBytes, err := os.ReadFile("/sys/bus/event_source/devices/i915/type")
	if err != nil {
		return -1, ErrCapabilityUnavailable
	}
	pmuType, err := strconv.ParseUint(strings.TrimSpace(string(pmuTypeBytes)), 10, 32)
	if err != nil {
		return -1, fmt.Errorf("invalid pmu type: %w", err)
	}

	eventBytes, err := os.ReadFile("/sys/bus/event_source/devices/i915/events/rcs0-busy")
	if err != nil {
		return -1, ErrCapabilityUnavailable
	}
	eventConfig, err := parseIntelPMUConfig(string(eventBytes))
	if err != nil {
		return -1, err
	}

	attr := unix.PerfEventAttr{
		Type:   uint32(pmuType),
		Size:   uint32(unsafe.Sizeof(unix.PerfEventAttr{})),
		Config: eventConfig,
	}

	fd, err := unix.PerfEventOpen(&attr, -1, 0, -1, unix.PERF_FLAG_FD_CLOEXEC)
	if err != nil {
		if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) || errors.Is(err, unix.ENODEV) {
			return -1, ErrCapabilityUnavailable
		}
		return -1, fmt.Errorf("perf_event_open: %w", err)
	}

	return fd, nil
}

func readIntelGPU(card string, fd int) (GPUStats, error) {
	if fd < 0 {
		return GPUStats{}, ErrCapabilityUnavailable
	}

	var buf [8]byte
	if _, err := unix.Read(fd, buf[:]); err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (intel): %w", err)
	}
	busyNs := binary.NativeEndian.Uint64(buf[:])

	freqMHz, err := readSysfsUint64Optional(filepath.Join("/sys/class/drm", card, "gt_act_freq_mhz"))
	if err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (intel freq): %w", err)
	}

	maxFreqMHz, err := readSysfsUint64Optional(filepath.Join("/sys/class/drm", card, "gt_max_freq_mhz"))
	if err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (intel max freq): %w", err)
	}

	return GPUStats{
		Card:       card,
		Vendor:     "intel",
		BusyNs:     &busyNs,
		FreqMHz:    freqMHz,
		MaxFreqMHz: maxFreqMHz,
	}, nil
}

// Close libera los descriptores perf_event abiertos al apagar el colector.
func (r *GPUReader) Close() {
	for _, gpu := range r.gpus {
		if gpu.perfFd >= 0 {
			_ = unix.Close(gpu.perfFd)
		}
	}
}

func parseIntelPMUConfig(raw string) (uint64, error) {
	for _, part := range strings.Split(strings.TrimSpace(raw), ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 && (kv[0] == "config" || kv[0] == "event") {
			return strconv.ParseUint(kv[1], 0, 64)
		}
	}
	return 0, fmt.Errorf("unsupported event format: %q", raw)
}

// === Nvidia ===

func readNvidiaGPU(card string) (GPUStats, error) {
	idx := strings.TrimPrefix(card, "card")

	out, err := exec.Command(
		"nvidia-smi",
		"-i", idx,
		"--query-gpu=utilization.gpu,clocks.current.graphics,clocks.max.graphics,memory.used,memory.total",
		"--format=csv,noheader,nounits",
	).Output()
	if err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (nvidia): %w", err)
	}

	parts := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(parts) < 4 {
		return GPUStats{}, fmt.Errorf("read gpu (nvidia): unexpected output %q", string(out))
	}

	busy, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (nvidia utilization): %w", err)
	}

	freqMHz, err := parseNvidiaOptionalUint64(parts[1])
	if err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (nvidia freq): %w", err)
	}

	vramUsedMiB, err := parseNvidiaOptionalUint64(parts[2])
	if err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (nvidia vram used): %w", err)
	}

	vramTotalMiB, err := parseNvidiaOptionalUint64(parts[3])
	if err != nil {
		return GPUStats{}, fmt.Errorf("read gpu (nvidia vram total): %w", err)
	}

	var vramUsedBytes, vramTotalBytes *uint64
	if vramUsedMiB != nil {
		b := *vramUsedMiB * 1024 * 1024
		vramUsedBytes = &b
	}
	if vramTotalMiB != nil {
		b := *vramTotalMiB * 1024 * 1024
		vramTotalBytes = &b
	}

	return GPUStats{
		Card:           card,
		Vendor:         "nvidia",
		UsagePercent:   &busy,
		FreqMHz:        freqMHz,
		VRAMUsedBytes:  vramUsedBytes,
		VRAMTotalBytes: vramTotalBytes,
	}, nil
}

// === Helpers de parseo ===

func readSysfsUint64Required(path string) (uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
}

// readSysfsUint64Optional devuelve nil sin error si el archivo no existe en ese
// hardware, pero propaga errores reales de E/S o parseo.
func readSysfsUint64Optional(path string) (*uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	val, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return nil, err
	}
	return &val, nil
}

// parseNvidiaOptionalUint64 ignora campos "[N/A]" o "[Not Supported]" que
// nvidia-smi devuelve en GPUs móviles/virtualizadas sin ese sensor.
func parseNvidiaOptionalUint64(raw string) (*uint64, error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "[") {
		return nil, nil
	}
	val, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return nil, err
	}
	return &val, nil
}
