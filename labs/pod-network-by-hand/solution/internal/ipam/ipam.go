package ipam

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"syscall"
)

// ErrSubnetExhausted is returned when no usable host IPs remain in the subnet.
var ErrSubnetExhausted = errors.New("subnet exhausted")

type storeData struct {
	Allocations map[string]string `json:"allocations"`
}

// Store manages file-locked IPv4 allocations for one CNI network.
type Store struct {
	dataFile string
	lockFile string
	prefix   netip.Prefix
}

// NewStore returns an IPAM store backed by dataDir for networkName and subnet.
func NewStore(dataDir, networkName, subnetCIDR string) (*Store, error) {
	if dataDir == "" {
		return nil, errors.New("dataDir is required")
	}
	if networkName == "" {
		return nil, errors.New("network name is required")
	}
	prefix, err := netip.ParsePrefix(subnetCIDR)
	if err != nil {
		return nil, fmt.Errorf("parse subnet %q: %w", subnetCIDR, err)
	}
	if !prefix.Addr().Is4() {
		return nil, fmt.Errorf("subnet %q must be IPv4", subnetCIDR)
	}
	if prefix.Bits() > 30 {
		return nil, fmt.Errorf("subnet %q must have prefix length <= 30", subnetCIDR)
	}
	return &Store{
		dataFile: filepath.Join(dataDir, networkName+".json"),
		lockFile: filepath.Join(dataDir, networkName+".lock"),
		prefix:   prefix.Masked(),
	}, nil
}

// Gateway returns the first usable host IP in the subnet (for example .1).
func (s *Store) Gateway() netip.Addr {
	return s.prefix.Addr().Next()
}

// Prefix returns the masked IPv4 subnet prefix.
func (s *Store) Prefix() netip.Prefix {
	return s.prefix
}

func (s *Store) broadcast() netip.Addr {
	bits := s.prefix.Bits()
	a := s.prefix.Addr().As4()
	val := uint32(a[0])<<24 | uint32(a[1])<<16 | uint32(a[2])<<8 | uint32(a[3])
	hostMask := uint32((1 << (32 - bits)) - 1)
	bcast := val | hostMask
	return netip.AddrFrom4([4]byte{
		byte(bcast >> 24),
		byte(bcast >> 16),
		byte(bcast >> 8),
		byte(bcast),
	})
}

func (s *Store) withLock(fn func(data *storeData) (bool, error)) error {
	if err := os.MkdirAll(filepath.Dir(s.dataFile), 0o700); err != nil {
		return fmt.Errorf("mkdir ipam dir: %w", err)
	}
	lf, err := os.OpenFile(s.lockFile, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open ipam lock: %w", err)
	}
	defer func() { _ = lf.Close() }()

	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("flock ipam: %w", err)
	}
	defer func() { _ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN) }()

	data := &storeData{Allocations: make(map[string]string)}
	raw, err := os.ReadFile(s.dataFile)
	if err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, data); err != nil {
			return fmt.Errorf("parse ipam store: %w", err)
		}
		if data.Allocations == nil {
			data.Allocations = make(map[string]string)
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read ipam store: %w", err)
	}

	dirty, err := fn(data)
	if err != nil {
		return err
	}
	if !dirty {
		return nil
	}

	out, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal ipam store: %w", err)
	}
	tmp := fmt.Sprintf("%s.tmp.%d", s.dataFile, os.Getpid())
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return fmt.Errorf("write temp ipam store: %w", err)
	}
	if err := os.Rename(tmp, s.dataFile); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename ipam store: %w", err)
	}
	return nil
}

// Allocate returns a unique IPv4 address for containerID, persisting it to disk.
func (s *Store) Allocate(containerID string) (netip.Addr, error) {
	if containerID == "" {
		return netip.Addr{}, errors.New("containerID is required")
	}
	var assigned netip.Addr
	err := s.withLock(func(data *storeData) (bool, error) {
		if existing, ok := data.Allocations[containerID]; ok {
			ip, err := netip.ParseAddr(existing)
			if err == nil && s.prefix.Contains(ip) {
				assigned = ip
				return false, nil
			}
		}

		used := make(map[string]bool, len(data.Allocations))
		for _, ipStr := range data.Allocations {
			used[ipStr] = true
		}

		gw := s.Gateway()
		bcast := s.broadcast()
		for cand := gw.Next(); cand.IsValid() && s.prefix.Contains(cand) && cand != bcast; cand = cand.Next() {
			if !used[cand.String()] {
				data.Allocations[containerID] = cand.String()
				assigned = cand
				return true, nil
			}
		}
		return false, ErrSubnetExhausted
	})
	return assigned, err
}

// Lookup returns the allocated IPv4 address for containerID if present.
func (s *Store) Lookup(containerID string) (netip.Addr, bool, error) {
	var found netip.Addr
	var ok bool
	err := s.withLock(func(data *storeData) (bool, error) {
		ipStr, exists := data.Allocations[containerID]
		if !exists {
			return false, nil
		}
		ip, err := netip.ParseAddr(ipStr)
		if err != nil {
			return false, err
		}
		found = ip
		ok = true
		return false, nil
	})
	return found, ok, err
}

// Release frees containerID's IPv4 allocation if present.
func (s *Store) Release(containerID string) error {
	if containerID == "" {
		return nil
	}
	return s.withLock(func(data *storeData) (bool, error) {
		if _, exists := data.Allocations[containerID]; !exists {
			return false, nil
		}
		delete(data.Allocations, containerID)
		return true, nil
	})
}
