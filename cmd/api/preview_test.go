package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vynza-backend/internal/config"
	"vynza-backend/internal/repository"
)

// TestPreview serves deterministic tones from an isolated in-memory catalog.
func TestPreview(t *testing.T) {
	if os.Getenv("VYNZA_PREVIEW") != "1" {
		t.Skip("opt-in browser fixture")
	}
	db, err := repository.NewDB("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dir := t.TempDir()
	for i := 1; i <= 4; i++ {
		name := string(rune('a'+i-1)) + ".wav"
		var buf bytes.Buffer
		const rate = 22050
		const n = rate * 14
		buf.WriteString("RIFF")
		add := func(value any) {
			if err := binary.Write(&buf, binary.LittleEndian, value); err != nil {
				t.Fatal(err)
			}
		}
		add(uint32(36 + 2*n))
		buf.WriteString("WAVEfmt ")
		add(uint32(16))
		add(uint16(1))
		add(uint16(1))
		add(uint32(rate))
		add(uint32(rate * 2))
		add(uint16(2))
		add(uint16(16))
		buf.WriteString("data")
		add(uint32(2 * n))
		for j := 0; j < n; j++ {
			add(int16(700 * math.Sin(2*math.Pi*float64(220+i*55)*float64(j)/rate)))
		}
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("UPDATE songs SET audio_url=?, duration=14, lyrics=? WHERE id=?", name, "[00:00.00] VYNZA\n[00:06.00] Feel every beat", i); err != nil {
			t.Fatal(err)
		}
	}
	server := &http.Server{Addr: "127.0.0.1:18887", Handler: routes(&config.Config{JWTSecret: rand.Text(), UploadAudio: dir}, db), ReadHeaderTimeout: 5 * time.Second}
	timer := time.AfterFunc(12*time.Minute, func() { server.Close() })
	defer timer.Stop()
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		t.Fatal(err)
	}
}
