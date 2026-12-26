package collector

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type PowerStats struct {
	Domain           string  `json:"domain"`
	Name             string  `json:"name"`
	EnergyUJ         uint64  `json:"energy_uj"`
	MaxEnergyRangeUJ *uint64 `json:"max_energy_range_uj,omitempty"`
}

type detectedPowerDomain struct {
	domain     string
	name       string
	energyPath string
	maxRangeUJ *uint64
}

type PowerReader struct {
	domains []detectedPowerDomain
}

// NewPowerReader barre /sys/class/powercap/intel-rapl* una sola vez al iniciar,
// omite espejos MMIO y valida permisos de lectura de energy_uj avisando por stderr.
func NewPowerReader() *PowerReader {
	r := &PowerReader{}
	r.scanRAPL()

	if len(r.domains) == 0 {
		fmt.Fprintln(os.Stderr, "read power: warning: no readable RAPL domains were found in /sys/class/powercapp")
	}

	return r
}

func (r *PowerReader) scanRAPL() {
	dirs, err := filepath.Glob("/sys/class/powercap/intel-rapl*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "power collector: warning: error listing powercap: %v\n", err)
		return
	}
	sort.Strings(dirs)

	for _, dir := range dirs {
		domain := filepath.Base(dir)

		// Ignorar directorios raíz y espejos MMIO para no duplicar package-0
		if domain == "intel-rapl" || strings.HasPrefix(domain, "intel-rapl-mmio") {
			continue
		}

		nameBytes, err := os.ReadFile(filepath.Join(dir, "name"))
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(os.Stderr, "power collector: warning: could not be read %s: %v\n", domain, err)
			}
			continue
		}
		name := strings.TrimSpace(string(nameBytes))

		energyPath := filepath.Join(dir, "energy_uj")
		if _, err := readSysfsUint64Required(energyPath); err != nil {
			if errors.Is(err, os.ErrPermission) {
				fmt.Fprintf(os.Stderr, "power collector: warning: no permissions to read %s (%s); root or a udev rule is required\n", energyPath, name)
			} else if !errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(os.Stderr, "power collector: warning: omiting %s (%s): %v\n", domain, name, err)
			}
			continue
		}

		maxRange, err := readSysfsUint64Optional(filepath.Join(dir, "max_energy_range_uj"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "power collector: warning: error reading max_energy_range_uj in %s (%s): %v\n", domain, name, err)
		}

		r.domains = append(r.domains, detectedPowerDomain{
			domain:     domain,
			name:       name,
			energyPath: energyPath,
			maxRangeUJ: maxRange,
		})
	}
}

func (r *PowerReader) Read() ([]PowerStats, error) {
	if len(r.domains) == 0 {
		return nil, ErrCapabilityUnavailable
	}

	var results []PowerStats
	for _, d := range r.domains {
		energyUJ, err := readSysfsUint64Required(d.energyPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read power (%s/%s): %w", d.domain, d.name, err)
		}

		results = append(results, PowerStats{
			Domain:           d.domain,
			Name:             d.name,
			EnergyUJ:         energyUJ,
			MaxEnergyRangeUJ: d.maxRangeUJ,
		})
	}

	if len(results) == 0 {
		return nil, ErrCapabilityUnavailable
	}

	return results, nil
}
