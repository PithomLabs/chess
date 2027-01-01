package updater

import (
	"fmt"

	"github.com/PithomLabs/chess/internal/system"
)

// AssetKind describes how an engine's release asset is packaged.
type AssetKind int

const (
	// AssetTarGz is a .tar.gz archive containing the executable.
	AssetTarGz AssetKind = iota
	// AssetRawBinary is the bare executable with no archive.
	AssetRawBinary
)

// EngineDef describes one downloadable engine in the built-in catalogue.
// Only official releases from the listed source are ever installed.
type EngineDef struct {
	ID         string // catalogue id, also the engines/<id> directory name
	Name       string // short display name, also the expected UCI name prefix
	ReleaseURL string // official latest-release API endpoint
	SourceURL  string // human-facing source/project page
	Licence    string // licence identifier shown in the UI
	BinaryName string // executable filename inside engines/<id>/<tag>/
	Kind       AssetKind
}

// Catalogue is the fixed set of downloadable engines. Adding an engine
// means adding a descriptor here; the download pipeline is shared.
var Catalogue = []EngineDef{
	{
		ID:         "stockfish",
		Name:       "Stockfish",
		ReleaseURL: "https://api.github.com/repos/official-stockfish/Stockfish/releases/latest",
		SourceURL:  "https://github.com/official-stockfish/Stockfish",
		Licence:    "GPL-3.0",
		BinaryName: "stockfish",
		Kind:       AssetTarGz,
	},
	{
		ID:         "reckless",
		Name:       "Reckless",
		ReleaseURL: "https://api.github.com/repos/codedeliveryservice/Reckless/releases/latest",
		SourceURL:  "https://github.com/codedeliveryservice/Reckless",
		Licence:    "AGPL-3.0",
		BinaryName: "reckless",
		Kind:       AssetRawBinary,
	},
}

// EngineByID returns the catalogue descriptor for id.
func EngineByID(id string) (EngineDef, bool) {
	for _, def := range Catalogue {
		if def.ID == id {
			return def, true
		}
	}
	return EngineDef{}, false
}

// AssetName maps architecture and CPU capabilities to this engine's
// official Linux release asset.
func (d EngineDef) AssetName(goarch string, cpu system.CPUFeatures) (string, error) {
	switch d.ID {
	case "stockfish":
		switch goarch {
		case "amd64":
			return "stockfish-linux-x86-64-universal.tar.gz", nil
		case "arm64":
			return "stockfish-linux-arm64-universal.tar.gz", nil
		case "riscv64":
			return "stockfish-linux-riscv64-universal.tar.gz", nil
		}
	case "reckless":
		if goarch != "amd64" {
			break
		}
		switch {
		case cpu.AVX512:
			return "reckless-linux-avx512", nil
		case cpu.AVX2:
			return "reckless-linux-avx2", nil
		default:
			return "reckless-linux-generic", nil
		}
	}
	return "", fmt.Errorf("unsupported architecture %q: no official %s Linux binary", goarch, d.Name)
}

// AssetForEngine returns this release's asset for the given engine.
func (r *Release) AssetForEngine(def EngineDef, goarch string, cpu system.CPUFeatures) (Asset, error) {
	want, err := def.AssetName(goarch, cpu)
	if err != nil {
		return Asset{}, err
	}
	for _, a := range r.Assets {
		if a.Name == want {
			return a, nil
		}
	}
	return Asset{}, fmt.Errorf("%s release %s does not provide %s", def.Name, r.TagName, want)
}
