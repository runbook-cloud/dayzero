package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const (
	opPut    byte = 1
	opDelete byte = 2
	// headerSize = 4 (crc32) + 1 (op) + 4 (keyLen) + 4 (valLen)
	headerSize = 13
	maxPayload = 16 << 20
)

type Store struct {
	dataDir           string
	walPath           string
	snapPath          string
	mu                sync.RWMutex
	data              map[string]string
	wal               *os.File
	tornTailTruncated bool
}

func OpenStore(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, fmt.Errorf("mkdir data-dir: %w", err)
	}
	s := &Store{
		dataDir:  dataDir,
		walPath:  filepath.Join(dataDir, "wal.log"),
		snapPath: filepath.Join(dataDir, "snapshot.json"),
		data:     make(map[string]string),
	}

	if err := s.loadSnapshot(); err != nil {
		return nil, err
	}

	f, err := os.OpenFile(s.walPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open wal: %w", err)
	}
	s.wal = f

	if err := s.replayWAL(); err != nil {
		_ = f.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) loadSnapshot() error {
	raw, err := os.ReadFile(s.snapPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read snapshot: %w", err)
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return fmt.Errorf("parse snapshot: %w", err)
	}
	return nil
}

func (s *Store) replayWAL() error {
	if _, err := s.wal.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek wal: %w", err)
	}

	var validOffset int64
	header := make([]byte, headerSize)

	for {
		n, err := io.ReadFull(s.wal, header)
		if err != nil {
			if errors.Is(err, io.EOF) && n == 0 {
				break
			}
			// Torn header at tail: truncate cleanly to last valid offset.
			s.tornTailTruncated = true
			break
		}

		wantCRC := binary.BigEndian.Uint32(header[0:4])
		op := header[4]
		keyLen := binary.BigEndian.Uint32(header[5:9])
		valLen := binary.BigEndian.Uint32(header[9:13])

		if (op != opPut && op != opDelete) || keyLen > maxPayload || valLen > maxPayload {
			s.tornTailTruncated = true
			break
		}

		payload := make([]byte, keyLen+valLen)
		if _, err := io.ReadFull(s.wal, payload); err != nil {
			// Torn payload at tail: truncate cleanly to last valid offset.
			s.tornTailTruncated = true
			break
		}

		h := crc32.NewIEEE()
		_, _ = h.Write(header[4:])
		_, _ = h.Write(payload)
		if h.Sum32() != wantCRC {
			s.tornTailTruncated = true
			break
		}

		key := string(payload[:keyLen])
		val := string(payload[keyLen:])
		switch op {
		case opPut:
			s.data[key] = val
		case opDelete:
			delete(s.data, key)
		}
		validOffset += int64(headerSize) + int64(keyLen) + int64(valLen)
	}

	if s.tornTailTruncated {
		if err := s.wal.Truncate(validOffset); err != nil {
			return fmt.Errorf("truncate torn wal tail: %w", err)
		}
		if err := s.wal.Sync(); err != nil {
			return fmt.Errorf("sync truncated wal: %w", err)
		}
	}
	if _, err := s.wal.Seek(validOffset, io.SeekStart); err != nil {
		return fmt.Errorf("seek wal end: %w", err)
	}
	return nil
}

func (s *Store) appendRecord(op byte, key, val string) error {
	keyBytes := []byte(key)
	valBytes := []byte(val)
	rec := make([]byte, headerSize+len(keyBytes)+len(valBytes))
	rec[4] = op
	binary.BigEndian.PutUint32(rec[5:9], uint32(len(keyBytes)))
	binary.BigEndian.PutUint32(rec[9:13], uint32(len(valBytes)))
	copy(rec[headerSize:], keyBytes)
	copy(rec[headerSize+len(keyBytes):], valBytes)
	binary.BigEndian.PutUint32(rec[0:4], crc32.ChecksumIEEE(rec[4:]))

	if _, err := s.wal.Write(rec); err != nil {
		return fmt.Errorf("write wal: %w", err)
	}
	if err := s.wal.Sync(); err != nil {
		return fmt.Errorf("fsync wal: %w", err)
	}
	return nil
}

func (s *Store) Put(key, val string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.appendRecord(opPut, key, val); err != nil {
		return err
	}
	s.data[key] = val
	return nil
}

func (s *Store) Get(key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	return v, ok
}

func (s *Store) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.appendRecord(opDelete, key, ""); err != nil {
		return err
	}
	delete(s.data, key)
	return nil
}

func (s *Store) Snapshot() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := json.Marshal(s.data)
	if err != nil {
		return 0, fmt.Errorf("marshal snapshot: %w", err)
	}

	tmpPath := s.snapPath + ".tmp"
	tmp, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, fmt.Errorf("create tmp snapshot: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return 0, fmt.Errorf("write tmp snapshot: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return 0, fmt.Errorf("sync tmp snapshot: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return 0, fmt.Errorf("close tmp snapshot: %w", err)
	}

	if err := os.Rename(tmpPath, s.snapPath); err != nil {
		return 0, fmt.Errorf("rename snapshot: %w", err)
	}
	if dir, err := os.Open(s.dataDir); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}

	if err := s.wal.Truncate(0); err != nil {
		return 0, fmt.Errorf("truncate wal: %w", err)
	}
	if _, err := s.wal.Seek(0, io.SeekStart); err != nil {
		return 0, fmt.Errorf("seek wal start: %w", err)
	}
	if err := s.wal.Sync(); err != nil {
		return 0, fmt.Errorf("sync truncated wal: %w", err)
	}
	return len(s.data), nil
}

func (s *Store) Stats() (int, int64, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var walBytes int64
	if info, err := s.wal.Stat(); err == nil {
		walBytes = info.Size()
	}
	return len(s.data), walBytes, s.tornTailTruncated
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wal == nil {
		return nil
	}
	_ = s.wal.Sync()
	err := s.wal.Close()
	s.wal = nil
	return err
}

func (s *Store) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("PUT /kv/{key}", func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("key")
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "read body failed", http.StatusBadRequest)
			return
		}
		if err := s.Put(key, string(body)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /kv/{key}", func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("key")
		val, ok := s.Get(key)
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(val))
	})
	mux.HandleFunc("DELETE /kv/{key}", func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("key")
		if err := s.Delete(key); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /snapshot", func(w http.ResponseWriter, _ *http.Request) {
		keys, err := s.Snapshot()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"keys":      keys,
			"wal_bytes": 0,
		})
	})
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, _ *http.Request) {
		keys, walBytes, torn := s.Stats()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"keys":                keys,
			"wal_bytes":           walBytes,
			"torn_tail_truncated": torn,
		})
	})
	return mux
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	dataDir := flag.String("data-dir", "", "directory for WAL and snapshot files")
	flag.Parse()

	if *dataDir == "" {
		fmt.Fprintln(os.Stderr, "wren-kv: --data-dir is required")
		os.Exit(2)
	}

	store, err := OpenStore(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "wren-kv: open store: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = store.Close() }()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           store.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "wren-kv: listen %s: %v\n", *addr, err)
		os.Exit(1)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case <-sigCh:
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(shutCtx)
		cancel()
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(os.Stderr, "wren-kv: serve error: %v\n", err)
			os.Exit(1)
		}
	}
}
