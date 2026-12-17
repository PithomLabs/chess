package updater

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// maxExtractedSize bounds the executable we are willing to extract.
const maxExtractedSize = 512 << 20

// ExtractStockfish safely extracts the Stockfish executable from a tar.gz
// archive into destDir/stockfish and returns its path.
//
// Entries are only accepted when they are regular files or directories whose
// cleaned path stays inside destDir. Symlinks, hardlinks, device files and
// path traversal are rejected outright.
func ExtractStockfish(archivePath, destDir string) (string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("read archive: %w", err)
	}
	defer gz.Close()

	root, err := filepath.Abs(destDir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}

	tr := tar.NewReader(gz)
	var extracted string
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("read archive: %w", err)
		}
		name := filepath.Clean(hdr.Name)
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return "", fmt.Errorf("archive entry escapes destination: %q", hdr.Name)
		}
		target := filepath.Join(root, name)
		if target != root && !strings.HasPrefix(target, root+string(os.PathSeparator)) {
			return "", fmt.Errorf("archive entry escapes destination: %q", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
			base := filepath.Base(name)
			if extracted != "" || !strings.HasPrefix(base, "stockfish") {
				continue
			}
			if hdr.Size > maxExtractedSize {
				return "", fmt.Errorf("archive entry too large: %q", hdr.Name)
			}
			dest := filepath.Join(root, "stockfish")
			if err := writeLimited(dest, tr, maxExtractedSize); err != nil {
				return "", err
			}
			extracted = dest
		default:
			return "", fmt.Errorf("archive contains unsupported entry type for %q", hdr.Name)
		}
	}
	if extracted == "" {
		return "", errors.New("archive does not contain a Stockfish executable")
	}
	return extracted, nil
}

func writeLimited(dest string, r io.Reader, limit int64) error {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(r, limit+1))
	if err != nil {
		out.Close()
		os.Remove(dest)
		return err
	}
	if n > limit {
		out.Close()
		os.Remove(dest)
		return errors.New("extracted file exceeds size limit")
	}
	if err := out.Close(); err != nil {
		os.Remove(dest)
		return err
	}
	return os.Chmod(dest, 0o755)
}
