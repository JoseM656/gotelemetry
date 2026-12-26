/*
	José Morata (moratajose656@gmail.com)

	This code is protected by the BSD 3-Clause License. I hope you find it useful.

*/

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/JoseM656/gotelemetry/internal/collector"
	"github.com/JoseM656/gotelemetry/internal/config"
	"github.com/JoseM656/gotelemetry/internal/runner"
)

// Se modifican en tiempo de compilación.
var BuildVersion = ""
var ConfigPath = ""

// Hardcodeado con intención.
var JSONVersion = "v1.2"

// Resuelto en la primera ejecución
var Hostname = ""

// Resuelve leer el hostname en la primera ejecución y guardarlo en Hostname
func getHostname() string {

	hostname, err := os.Hostname()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: unable to obtain the device's hostname: %v\n", err)
		os.Exit(1)
	}

	return hostname
}

// Resuelve encontrar el path de la configuración
func fallbackPath() string {
	// 1. Inyectado desde el Makefile o CLI
	if ConfigPath != "" {
		parsedConfigPath := fixPath(ConfigPath)
		return parsedConfigPath
	}

	// 2. Por env
	if envPath := os.Getenv("GOTELEMETRY_CONFIG_PATH"); envPath != "" {
		parsedEnvPath := fixPath(envPath)
		return parsedEnvPath
	}

	// 3. Default
	fmt.Fprintln(os.Stderr, "fallback: no config path or env selected, using default /etc/gotelemetry/config.yml (may require sudo if missing :p)")
	return "/etc/gotelemetry/config.yml"
}

// Expande el símbolo ~ al directorio home real del usuario
func fixPath(path string) string {
	// 1. ¿empieza con "~/"?
	if !strings.HasPrefix(path, "~/") {
		return path
	}

	// 2. Empieza, se necesita conseguir ruta absoluta.
	home, err := os.UserHomeDir()
	if err != nil {
		// Sí o sí hay que parsear la expresión "~/", caso contrario se crea una carpeta fantasma
		// con el nombre literal "~", pero si no hay un usuario mejor abortar y avisar.
		fmt.Fprintf(os.Stderr, "There is not a user space or could not parse '~/' in path: %v\n", err)
		os.Exit(1)
	}

	// 3. Reemplaza el ~ por la ruta absoluta del home
	return filepath.Join(home, path[2:])
}

// Carga o crea la configuración segun el path
func loadPath(path string) config.Config {

	cfg, created, err := config.Load(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error loading %q: %v\n", path, err)
		os.Exit(1)
	}

	if created {
		fmt.Fprintf(os.Stderr, "config: %q not found. Regenerating...\n", path)

	} else {
		fmt.Fprintf(os.Stderr, "config loaded: %q\n", path)
	}

	return cfg

}

func main() {

	// === Procesar argumentos desde cli.go ===

	opts := ParseFlags()

	// Si el usuario pasó un flag explícito de path por CLI se sincroniza.
	// ESTO SOLO SE QUEDA EN RAM.
	if opts.ConfigPath != "" {
		ConfigPath = opts.ConfigPath
	}

	// Evaluar cual argumento se ejecuta.
	switch opts.Command {
	case "version":
		fmt.Printf("go telemetry version %v\n", BuildVersion)
		os.Exit(0)

	case "regen":

		ConfigPath = fallbackPath()
		err := config.SaveDefault(ConfigPath)
		if err != nil {
			fmt.Printf("error regenerating in %q: %v\n", ConfigPath, err)
			os.Exit(1)
		}
		fmt.Printf("config regenerated in %v\n", ConfigPath)
		os.Exit(0)

	case "path":
		ConfigPath = fallbackPath()
		fmt.Printf("The config path is aiming to: %q\n", ConfigPath)
		os.Exit(0)

	case "info":

		static, err := collector.ReadSystemInfo()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error parsing static information:%v", err)
			os.Exit(1)
		}

		out, err := json.MarshalIndent(static, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error with CLI output:%v", err)
			os.Exit(1)
		}

		fmt.Println(string(out))

	// Si se ejecuta gotelemetry sin opción cobra activa rootCmd.
	case "daemon":
		// Consultar hostname
		Hostname = getHostname()

		// Cargar path
		ConfigPath = fallbackPath()
		cfg := loadPath(ConfigPath)

		// Cargar hostname y versión.
		runner.SetMetadata(Hostname, JSONVersion)

		// Cargar configuracion en runner
		runner.Run(cfg)

	}

}
