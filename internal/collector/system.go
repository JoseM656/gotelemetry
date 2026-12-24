package collector

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"
)

type SystemInfo struct {
	OS      OSInfo        `json:"os"`
	CPU     CPUInfo       `json:"cpu"`
	Memory  MemoryInfo    `json:"memory"`
	Storage []StorageInfo `json:"storage"`
	GPU     []GPUInfo     `json:"gpu"`
}

type OSInfo struct {
	Hostname string `json:"hostname"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Kernel   string `json:"kernel"`
	Arch     string `json:"arch"`
}

type CPUInfo struct {
	Model      string  `json:"model"`
	Vendor     string  `json:"vendor"`
	Cores      uint64  `json:"cores"`
	Threads    uint64  `json:"threads"`
	MaxFreqMHz *uint64 `json:"max_freq_mhz,omitempty"`
}

type MemoryInfo struct {
	RAMTotalKB  uint64 `json:"ram_total_kb"`
	SwapTotalKB uint64 `json:"swap_total_kb"`
}

type StorageInfo struct {
	Device     string `json:"device"`
	MountPoint string `json:"mount_point"`
	FSType     string `json:"fs_type"`
	TotalBytes uint64 `json:"total_bytes"`
}

type GPUInfo struct {
	Card   string `json:"card"`
	Vendor string `json:"vendor"`
	BusID  string `json:"bus_id,omitempty"`
}

// ReadSystemInfo reúne la información estática de hardware y sistema operativo.
func ReadSystemInfo() (SystemInfo, error) {
	osInfo, err := readOSInfo()
	if err != nil {
		return SystemInfo{}, err
	}

	cpuInfo, err := readCPUInfo()
	if err != nil {
		return SystemInfo{}, err
	}

	memInfo, err := readMemoryInfo()
	if err != nil {
		return SystemInfo{}, err
	}

	storageInfo, err := readStorageInfo()
	if err != nil {
		return SystemInfo{}, err
	}

	gpuInfo := readGPUInfo()

	return SystemInfo{
		OS:      osInfo,
		CPU:     cpuInfo,
		Memory:  memInfo,
		Storage: storageInfo,
		GPU:     gpuInfo,
	}, nil
}

// === OS ===

func readOSInfo() (OSInfo, error) {
	hostname, err := os.Hostname()
	if err != nil {
		return OSInfo{}, fmt.Errorf("read os hostname: %w", err)
	}

	var uname unix.Utsname
	if err := unix.Uname(&uname); err != nil {
		return OSInfo{}, fmt.Errorf("read os uname: %w", err)
	}

	info := OSInfo{
		Hostname: hostname,
		Name:     runtime.GOOS,
		Kernel:   unameFieldToString(uname.Release[:]),
		Arch:     runtime.GOARCH,
	}

	// /etc/os-release da el nombre y versión real de la distro.
	if data, err := os.ReadFile("/etc/os-release"); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			line := scanner.Text()
			if val, ok := strings.CutPrefix(line, "NAME="); ok {
				info.Name = strings.Trim(val, `"`)
			} else if val, ok := strings.CutPrefix(line, "VERSION_ID="); ok {
				info.Version = strings.Trim(val, `"`)
			}
		}
	}

	return info, nil
}

func unameFieldToString(raw []byte) string {
	n := bytes.IndexByte(raw, 0)
	if n == -1 {
		n = len(raw)
	}
	return string(raw[:n])
}

// === CPU ===

func readCPUInfo() (CPUInfo, error) {
	data, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return CPUInfo{}, fmt.Errorf("read cpu info: %w", err)
	}

	info := CPUInfo{
		Threads: uint64(runtime.NumCPU()),
	}

	seenCores := make(map[string]struct{})
	var physID, coreID string

	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			if physID != "" && coreID != "" {
				seenCores[physID+":"+coreID] = struct{}{}
			}
			physID, coreID = "", ""
			continue
		}

		kv := strings.SplitN(line, ":", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.TrimSpace(kv[0])
		val := strings.TrimSpace(kv[1])

		switch key {
		case "model name":
			if info.Model == "" {
				info.Model = val
			}
		case "vendor_id":
			if info.Vendor == "" {
				info.Vendor = val
			}
		case "physical id":
			physID = val
		case "core id":
			coreID = val
		}
	}

	if physID != "" && coreID != "" {
		seenCores[physID+":"+coreID] = struct{}{}
	}
	if len(seenCores) > 0 {
		info.Cores = uint64(len(seenCores))
	} else {
		info.Cores = info.Threads
	}

	// Reutiliza el helper que ya tienes en cpu.go
	if _, maxMHz, err := readCPUFreqsMHz(); err == nil {
		info.MaxFreqMHz = maxMHz
	}

	return info, nil
}

// === Memoria (reutiliza ReadRAM y ReadSwap) ===

func readMemoryInfo() (MemoryInfo, error) {
	ram, err := ReadRAM()
	if err != nil {
		return MemoryInfo{}, fmt.Errorf("read memory info (ram): %w", err)
	}

	swap, err := ReadSwap()
	if err != nil {
		return MemoryInfo{}, fmt.Errorf("read memory info (swap): %w", err)
	}

	return MemoryInfo{
		RAMTotalKB:  ram.TotalKB,
		SwapTotalKB: swap.TotalKB,
	}, nil
}

// === Almacenamiento ===

func readStorageInfo() ([]StorageInfo, error) {
	f, err := os.Open("/proc/self/mounts")
	if err != nil {
		return nil, fmt.Errorf("read storage info: %w", err)
	}
	defer f.Close()

	var results []StorageInfo
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 {
			continue
		}

		device := fields[0]
		mountPoint := fields[1]
		fsType := fields[2]

		// Filtrar pseudo-filesystems que no son almacenamiento real
		if !strings.HasPrefix(device, "/dev/") {
			continue
		}

		var stat unix.Statfs_t
		if err := unix.Statfs(mountPoint, &stat); err != nil {
			continue
		}

		totalBytes := stat.Blocks * uint64(stat.Bsize)
		if totalBytes == 0 {
			continue
		}

		results = append(results, StorageInfo{
			Device:     device,
			MountPoint: mountPoint,
			FSType:     fsType,
			TotalBytes: totalBytes,
		})
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read storage info: %w", err)
	}

	return results, nil
}

// === GPU (reutiliza discoverDRMCards y detectGPUVendor) ===

func readGPUInfo() []GPUInfo {
	cards := discoverDRMCards()
	if len(cards) == 0 {
		cards = discoverDRMCards()
	}

	var results []GPUInfo
	for _, card := range cards {
		if card == "" {
			continue
		}
		devicePath := filepath.Join("/sys/class/drm", card, "device")
		vendor := detectGPUVendor(devicePath)
		if vendor == gpuVendorNone {
			continue
		}

		vendorName := ""
		switch vendor {
		case gpuVendorAMD:
			vendorName = "amd"
		case gpuVendorIntel:
			vendorName = "intel"
		case gpuVendorNvidia:
			vendorName = "nvidia"
		}

		results = append(results, GPUInfo{
			Card:   card,
			Vendor: vendorName,
			BusID:  readPCIBusID(devicePath),
		})
	}

	return results
}

func readPCIBusID(devicePath string) string {
	data, err := os.ReadFile(filepath.Join(devicePath, "uevent"))
	if err != nil {
		return ""
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		if val, ok := strings.CutPrefix(scanner.Text(), "PCI_SLOT_NAME="); ok {
			return strings.TrimSpace(val)
		}
	}
	return ""
}
