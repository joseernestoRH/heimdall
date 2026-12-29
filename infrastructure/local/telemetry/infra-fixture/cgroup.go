package main

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// usage is what one container consumes and may consume. Zero limits are unset.
type usage struct {
	cpuSeconds, cpuLimit float64
	memory, memoryLimit  float64
}

func readFile(dir, name string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimSpace(string(b)), err
}

func stat(dir, name, key string) (float64, error) {
	s, err := readFile(dir, name)
	if err != nil {
		return 0, err
	}
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 2 && f[0] == key {
			return strconv.ParseFloat(f[1], 64)
		}
	}
	return 0, errors.New(name + " lacks " + key)
}

// readCgroup reads the cgroup v2 files of this container.
func readCgroup(dir string) (usage, error) {
	var u usage
	usec, err := stat(dir, "cpu.stat", "usage_usec")
	if err != nil {
		return u, err
	}
	u.cpuSeconds = usec / 1e6
	cur, err := readFile(dir, "memory.current")
	if err != nil {
		return u, err
	}
	if u.memory, err = strconv.ParseFloat(cur, 64); err != nil {
		return u, err
	}
	if inactive, err := stat(dir, "memory.stat", "inactive_file"); err == nil && inactive < u.memory {
		u.memory -= inactive
	}
	if s, err := readFile(dir, "cpu.max"); err == nil {
		if f := strings.Fields(s); len(f) == 2 && f[0] != "max" {
			q, e1 := strconv.ParseFloat(f[0], 64)
			p, e2 := strconv.ParseFloat(f[1], 64)
			if e1 == nil && e2 == nil && p > 0 {
				u.cpuLimit = q / p
			}
		}
	}
	if s, err := readFile(dir, "memory.max"); err == nil {
		u.memoryLimit, _ = strconv.ParseFloat(s, 64)
	}
	return u, nil
}

var sink []byte

// burn holds memory and keeps one core busy, so the limits of this container
// are reached.
func burn() {
	sink = make([]byte, 80<<20)
	for i := 0; i < len(sink); i += 4096 {
		sink[i] = 1
	}
	for i := 0; ; i = (i + 4096) % len(sink) {
		sink[i]++
	}
}
