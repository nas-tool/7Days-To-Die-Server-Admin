package update

import (
	"os"
	"strconv"
	"strings"
)

func compareVersions(left, right string) int {
	a := parseVersion(left)
	b := parseVersion(right)
	for index := 0; index < 3; index++ {
		if a[index] > b[index] {
			return 1
		}
		if a[index] < b[index] {
			return -1
		}
	}
	return 0
}

func parseVersion(raw string) [3]int {
	var parsed [3]int
	trimmed := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if index := strings.IndexAny(trimmed, "-+"); index >= 0 {
		trimmed = trimmed[:index]
	}
	parts := strings.Split(trimmed, ".")
	for index := 0; index < len(parts) && index < 3; index++ {
		value, err := strconv.Atoi(strings.TrimSpace(parts[index]))
		if err != nil {
			return parsed
		}
		parsed[index] = value
	}
	return parsed
}

func looksExecutable(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	header := make([]byte, 4)
	if _, err := file.Read(header); err != nil {
		return false
	}
	switch header[0] {
	case 0x7f:
		return header[1] == 'E' && header[2] == 'L' && header[3] == 'F'
	case 'M':
		return header[1] == 'Z'
	case 0xcf, 0xce, 0xca:
		return true
	default:
		return false
	}
}

func copyFile(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer output.Close()
	if _, err := output.ReadFrom(input); err != nil {
		return err
	}
	return output.Sync()
}
