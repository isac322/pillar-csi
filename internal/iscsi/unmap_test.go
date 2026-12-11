/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package iscsi

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func makeVPDPageB2(tpu bool) []byte {
	buf := make([]byte, 8)
	buf[1] = vpdPageBlockProvisioning
	binary.BigEndian.PutUint16(buf[2:4], 4)
	if tpu {
		buf[5] = vpdBlockProvisioningTPUBit
	}
	return buf
}

func makeVPDPageB0(totalLen int, pageLen uint16, maxUnmapLBA, maxUnmapDesc uint32) []byte {
	buf := make([]byte, totalLen)
	buf[1] = vpdPageBlockLimits
	binary.BigEndian.PutUint16(buf[2:4], pageLen)
	if totalLen >= 28 {
		binary.BigEndian.PutUint32(buf[20:24], maxUnmapLBA)
		binary.BigEndian.PutUint32(buf[24:28], maxUnmapDesc)
	}
	return buf
}

type sysfsUnmapFixture struct {
	hctl            string
	devPath         string
	provModePath    string
	pgb2Path        string
	pgb0Path        string
	lbsPath         string
	granularityPath string
	discardMaxPath  string
}

func (f sysfsUnmapFixture) lun() lunDevice {
	return lunDevice{HCTL: f.hctl, LUN: 0, Block: "sdb"}
}

func reconcileTest(h *harness, f sysfsUnmapFixture) error {
	return h.ini.reconcileShortVPDUnmap(1, f.lun(), f.devPath, preRescanUnmapState{})
}

func setupSysfsUnmapFixture(t *testing.T, root string) sysfsUnmapFixture {
	t.Helper()
	hctl := mkSysfsLUN(t, root, 1, 11, 0, "sdb", "8:16")
	devDir := filepath.Join(root, "class", "scsi_device", hctl, "device")
	fix := sysfsUnmapFixture{
		hctl:            hctl,
		devPath:         filepath.Join(root, "dev", "sdb"),
		provModePath:    filepath.Join(devDir, "scsi_disk", hctl, "provisioning_mode"),
		pgb2Path:        filepath.Join(devDir, "vpd_pgb2"),
		pgb0Path:        filepath.Join(devDir, "vpd_pgb0"),
		lbsPath:         filepath.Join(devDir, "block", "sdb", "queue", "logical_block_size"),
		granularityPath: filepath.Join(devDir, "block", "sdb", "queue", "discard_granularity"),
		discardMaxPath:  filepath.Join(devDir, "block", "sdb", "queue", "discard_max_bytes"),
	}
	writeFile(t, fix.provModePath, "disabled\n")
	writeBytes(t, fix.pgb2Path, makeVPDPageB2(true))
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 8388607, 1))
	writeFile(t, fix.lbsPath, "512\n")
	writeFile(t, fix.granularityPath, "4096\n")
	writeFile(t, fix.discardMaxPath, "2147483136\n")
	return fix
}

func writeBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func chmodForTest(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, 0o600); err != nil {
			t.Logf("restore mode on %s: %v", path, err)
		}
	})
}

func TestVPDPageParsers(t *testing.T) {
	wrongCodeB2 := makeVPDPageB2(true)
	wrongCodeB2[1] = 0xb0
	for _, tc := range []struct {
		name string
		raw  []byte
		want bool
	}{
		{"LBPU enabled", makeVPDPageB2(true), true},
		{"LBPU disabled", makeVPDPageB2(false), false},
		{"wrong page code", wrongCodeB2, false},
		{"short buffer", makeVPDPageB2(true)[:7], false},
	} {
		if got := vpdPageB2SupportsUnmap(tc.raw); got != tc.want {
			t.Errorf("%s: vpdPageB2SupportsUnmap = %v, want %v", tc.name, got, tc.want)
		}
	}

	wrongCodeB0 := makeVPDPageB0(44, 40, 8388607, 1)
	wrongCodeB0[1] = 0xb1
	for _, tc := range []struct {
		name    string
		raw     []byte
		wantLBA uint32
		wantOK  bool
	}{
		{"44-byte truncated page", makeVPDPageB0(44, 40, 8388607, 1), 8388607, true},
		{"52-byte truncated page", makeVPDPageB0(52, 48, 1024, 2), 1024, true},
		{"full 64-byte page", makeVPDPageB0(64, 60, 8388607, 1), 0, false},
		{"16-byte page", makeVPDPageB0(16, 12, 0, 0), 0, false},
		{"wrong page code", wrongCodeB0, 0, false},
		{"pageLen+4 below 44", makeVPDPageB0(44, 36, 8388607, 1), 0, false},
		{"pageLen+4 exceeds raw len", makeVPDPageB0(44, 44, 8388607, 1), 0, false},
		{"zero max_unmap_lba_count", makeVPDPageB0(44, 40, 0, 1), 0, false},
		{"zero max_unmap_block_desc_count", makeVPDPageB0(44, 40, 8388607, 0), 0, false},
	} {
		lba, ok := parseShortBlockLimitsUnmap(tc.raw)
		if lba != tc.wantLBA || ok != tc.wantOK {
			t.Errorf("%s: parseShortBlockLimitsUnmap = (%d, %v), want (%d, %v)", tc.name, lba, ok, tc.wantLBA, tc.wantOK)
		}
	}
}

func TestComputeAlignedDiscardMaxBytes(t *testing.T) {
	for _, tc := range []struct {
		name                             string
		maxLBA                           uint32
		lbs, currentMaxBytes, gran, want uint64
	}{
		{"target smaller aligned down", 100, 512, 1 << 30, 4096, 49152},
		{"target >= current keeps current", 8388607, 512, 1 << 30, 4096, 1 << 30},
		{"zero granularity aligns to 512", 10, 512, 8192, 0, 5120},
		{"overflow guard", math.MaxUint32, 4096, 65536, 4096, 65536},
		{"zero logical block size", 100, 0, 65536, 4096, 0},
	} {
		got := computeAlignedDiscardMaxBytes(tc.maxLBA, tc.lbs, tc.currentMaxBytes, tc.gran)
		if got != tc.want {
			t.Errorf("%s: computeAlignedDiscardMaxBytes = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestReconcileShortVPDUnmap_EnablesAndClamps(t *testing.T) {
	h := newHarness(t)
	fix := setupSysfsUnmapFixture(t, h.root)
	// 1001 * 512 = 512512 -> aligned down to 4096 = 512000.
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 1001, 1))
	writeFile(t, fix.discardMaxPath, "2147483136\n")

	modeDuringClaim := ""
	h.nodes.claimHook = func() {
		modeDuringClaim = readFileT(t, fix.provModePath)
	}

	if err := reconcileTest(h, fix); err != nil {
		t.Fatal(err)
	}
	if h.nodes.claimCalls != 1 || h.nodes.activeClaims != 0 {
		t.Errorf("claims: calls=%d active=%d, want 1 and 0", h.nodes.claimCalls, h.nodes.activeClaims)
	}
	if modeDuringClaim != "disabled\n" {
		t.Errorf("provisioning_mode when claim acquired = %q, want disabled\\n", modeDuringClaim)
	}
	if got := readFileT(t, fix.provModePath); got != "unmap" {
		t.Errorf("provisioning_mode = %q, want %q", got, "unmap")
	}
	if got := readFileT(t, fix.discardMaxPath); got != "512000" {
		t.Errorf("discard_max_bytes = %q, want %q", got, "512000")
	}
}

func TestReconcileShortVPDUnmap_PreservesSmallerKernelLimit(t *testing.T) {
	h := newHarness(t)
	fix := setupSysfsUnmapFixture(t, h.root)
	// 8388607 * 512 = 4294966784 > 1048576; 0400 proves discard_max_bytes is not rewritten.
	writeFile(t, fix.discardMaxPath, "1048576\n")
	chmodForTest(t, fix.discardMaxPath, 0o400)

	if err := reconcileTest(h, fix); err != nil {
		t.Fatal(err)
	}
	if h.nodes.claimCalls != 0 {
		t.Errorf("claimCalls = %d, want 0 when max_unmap_lba >= SD_MAX_WS16_BLOCKS", h.nodes.claimCalls)
	}
	if got := readFileT(t, fix.provModePath); got != "unmap" {
		t.Errorf("provisioning_mode = %q, want %q", got, "unmap")
	}
	if got := readFileT(t, fix.discardMaxPath); got != "1048576\n" {
		t.Errorf("discard_max_bytes = %q, want %q", got, "1048576\n")
	}
}

func TestReconcileShortVPDUnmap_ClampsAlreadyUnmap(t *testing.T) {
	h := newHarness(t)
	fix := setupSysfsUnmapFixture(t, h.root)
	writeFile(t, fix.provModePath, "unmap\n")
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 1001, 1))
	writeFile(t, fix.discardMaxPath, "2147483136\n")

	if err := reconcileTest(h, fix); err != nil {
		t.Fatal(err)
	}
	if got := readFileT(t, fix.discardMaxPath); got != "512000" {
		t.Errorf("discard_max_bytes = %q, want %q", got, "512000")
	}
}

func TestReconcileShortVPDUnmap_SkipsWhenHeldAndNotAtomicallyCapped(t *testing.T) {
	h := newHarness(t)
	fix := setupSysfsUnmapFixture(t, h.root)
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 1001, 1))
	h.nodes.busy = true

	if err := reconcileTest(h, fix); err != nil {
		t.Fatalf("busy skip returned error: %v", err)
	}
	if h.nodes.claimCalls != 1 {
		t.Errorf("claimCalls = %d, want 1", h.nodes.claimCalls)
	}
	if got := readFileT(t, fix.provModePath); got != "disabled\n" {
		t.Errorf("provisioning_mode = %q, want disabled\\n (must not open uncapped window)", got)
	}
}

func TestReconcileShortVPDUnmap_NoOp(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(t *testing.T, f sysfsUnmapFixture) lunDevice
	}{
		{
			name: "empty block name",
			mutate: func(_ *testing.T, f sysfsUnmapFixture) lunDevice {
				return lunDevice{HCTL: f.hctl, LUN: 0, Block: ""}
			},
		},
		{
			name: "already unmap and within limit",
			mutate: func(t *testing.T, f sysfsUnmapFixture) lunDevice {
				writeFile(t, f.provModePath, "unmap\n")
				return f.lun()
			},
		},
		{
			name: "non-thin full mode",
			mutate: func(t *testing.T, f sysfsUnmapFixture) lunDevice {
				writeFile(t, f.provModePath, "full\n")
				return f.lun()
			},
		},
		{
			name: "full 64-byte vpd_pgb0",
			mutate: func(t *testing.T, f sysfsUnmapFixture) lunDevice {
				writeBytes(t, f.pgb0Path, makeVPDPageB0(64, 60, 8388607, 1))
				return f.lun()
			},
		},
		{
			name: "vpd_pgb2 LBPU disabled",
			mutate: func(t *testing.T, f sysfsUnmapFixture) lunDevice {
				writeBytes(t, f.pgb2Path, makeVPDPageB2(false))
				return f.lun()
			},
		},
		{
			name: "missing provisioning_mode",
			mutate: func(t *testing.T, f sysfsUnmapFixture) lunDevice {
				if err := os.Remove(f.provModePath); err != nil {
					t.Fatal(err)
				}
				return f.lun()
			},
		},
		{
			name: "missing vpd_pgb2",
			mutate: func(t *testing.T, f sysfsUnmapFixture) lunDevice {
				if err := os.Remove(f.pgb2Path); err != nil {
					t.Fatal(err)
				}
				return f.lun()
			},
		},
		{
			name: "missing vpd_pgb0",
			mutate: func(t *testing.T, f sysfsUnmapFixture) lunDevice {
				if err := os.Remove(f.pgb0Path); err != nil {
					t.Fatal(err)
				}
				return f.lun()
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			fix := setupSysfsUnmapFixture(t, h.root)
			dev := tc.mutate(t, fix)
			beforeMode, modeErr := os.ReadFile(fix.provModePath)
			beforeDiscard := readFileT(t, fix.discardMaxPath)

			err := h.ini.reconcileShortVPDUnmap(1, dev, fix.devPath, preRescanUnmapState{})
			if err != nil {
				t.Fatalf("reconcileShortVPDUnmap: %v", err)
			}
			if modeErr == nil {
				if got := readFileT(t, fix.provModePath); got != string(beforeMode) {
					t.Errorf("provisioning_mode mutated from %q to %q", string(beforeMode), got)
				}
			}
			if got := readFileT(t, fix.discardMaxPath); got != beforeDiscard {
				t.Errorf("discard_max_bytes mutated from %q to %q", beforeDiscard, got)
			}
		})
	}
}

func TestReconcileShortVPDUnmap_ValidationRollback(t *testing.T) {
	for _, tc := range []struct {
		name     string
		setup    func(t *testing.T, f sysfsUnmapFixture)
		wantText string
	}{
		{
			name: "zero discard_max_bytes after enabling unmap",
			setup: func(t *testing.T, f sysfsUnmapFixture) {
				writeFile(t, f.discardMaxPath, "0\n")
			},
			wantText: "got 0",
		},
		{
			name: "target limit smaller than granularity yields want=0",
			setup: func(t *testing.T, f sysfsUnmapFixture) {
				writeBytes(t, f.pgb0Path, makeVPDPageB0(44, 40, 4, 1))
			},
			wantText: "discard_max_bytes is 0",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			fix := setupSysfsUnmapFixture(t, h.root)
			tc.setup(t, fix)

			err := reconcileTest(h, fix)
			if err == nil || !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("err = %v, want %q", err, tc.wantText)
			}
			if got := readFileT(t, fix.provModePath); got != "disabled" {
				t.Errorf("provisioning_mode after rollback = %q, want disabled", got)
			}
		})
	}
}

func TestReconcileShortVPDUnmap_WriteErrorRollback(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod does not restrict root file access")
	}

	h1 := newHarness(t)
	fix1 := setupSysfsUnmapFixture(t, h1.root)
	chmodForTest(t, fix1.provModePath, 0o400)
	err := reconcileTest(h1, fix1)
	if err == nil || !strings.Contains(err.Error(), fix1.provModePath) {
		t.Fatalf("unwritable provisioning_mode err = %v, want path %s", err, fix1.provModePath)
	}

	// Read-back failure on provisioning_mode after write succeeds must roll back to disabled.
	h2 := newHarness(t)
	fix2 := setupSysfsUnmapFixture(t, h2.root)
	chmodForTest(t, fix2.provModePath, 0o200)
	err = enableUnmapProvisioning(fix2.provModePath)
	if err == nil || !strings.Contains(err.Error(), "verify") {
		t.Fatalf("unreadable provisioning_mode readback err = %v, want verify error", err)
	}
	err = os.Chmod(fix2.provModePath, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if got := readFileT(t, fix2.provModePath); got != "disabled" {
		t.Errorf("provisioning_mode after read-back rollback = %q, want disabled", got)
	}

	h3 := newHarness(t)
	fix3 := setupSysfsUnmapFixture(t, h3.root)
	writeBytes(t, fix3.pgb0Path, makeVPDPageB0(44, 40, 1024, 1))
	chmodForTest(t, fix3.discardMaxPath, 0o400)
	err = reconcileTest(h3, fix3)
	if err == nil || !strings.Contains(err.Error(), fix3.discardMaxPath) {
		t.Fatalf("unwritable discard_max_bytes err = %v, want path %s", err, fix3.discardMaxPath)
	}
	if got := readFileT(t, fix3.provModePath); got != "disabled" {
		t.Errorf("provisioning_mode after rollback = %q, want disabled", got)
	}

	h4 := newHarness(t)
	fix4 := setupSysfsUnmapFixture(t, h4.root)
	writeBytes(t, fix4.pgb0Path, makeVPDPageB0(44, 40, 1024, 1))
	h4.nodes.claimErr = errors.New("injected claim failure")
	err = reconcileTest(h4, fix4)
	if err == nil || !strings.Contains(err.Error(), "injected claim failure") {
		t.Fatalf("claimErr err = %v, want injected claim failure", err)
	}
}

func TestDeviceForLUNReconcileShortVPDUnmap(t *testing.T) {
	h := newHarness(t)
	h.start()
	s, err := h.ini.Login(context.Background(), h.params())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h.root, "class", "scsi_host", "host11", "scan"), "")
	fix := setupSysfsUnmapFixture(t, h.root)
	// 2049 * 512 = 1049088 -> aligned down to 4096 = 1048576.
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 2049, 1))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dev, err := h.ini.DeviceForLUN(ctx, s, 0)
	if err != nil {
		t.Fatalf("DeviceForLUN: %v", err)
	}
	if dev != filepath.Join(h.dev, "sdb") {
		t.Errorf("device = %s", dev)
	}
	if h.nodes.claimCalls != 1 || h.nodes.activeClaims != 0 {
		t.Errorf("DeviceForLUN claims: calls=%d active=%d, want 1 and 0", h.nodes.claimCalls, h.nodes.activeClaims)
	}
	if got := readFileT(t, fix.provModePath); got != "unmap" {
		t.Errorf("DeviceForLUN provisioning_mode = %q, want unmap", got)
	}
	if got := readFileT(t, fix.discardMaxPath); got != strconv.FormatUint(1048576, 10) {
		t.Errorf("DeviceForLUN discard_max_bytes = %q, want 1048576", got)
	}
}

func TestRescanReconcileShortVPDUnmap(t *testing.T) {
	h := newHarness(t)
	h.start()
	s, err := h.ini.Login(context.Background(), h.params())
	if err != nil {
		t.Fatal(err)
	}
	fix := setupSysfsUnmapFixture(t, h.root)
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 2049, 1))
	h.nodes.busy = true

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Busy legacy device with mode=disabled must not open an uncapped window on rescan.
	err = h.ini.Rescan(ctx, testTarget, h.params().Portal)
	if err != nil {
		t.Fatalf("Rescan on busy legacy disabled device: %v", err)
	}
	if got := readFileT(t, fix.provModePath); got != "disabled\n" {
		t.Errorf("Rescan on busy legacy device mutated provisioning_mode = %q, want disabled\\n", got)
	}

	// Previously capped mounted device: pre-rescan snapshot records ("unmap", 1048576),
	// so Rescan restores "unmap" atomically without calling claimExclusive.
	claimsBefore := h.nodes.claimCalls
	writeFile(t, fix.provModePath, "unmap\n")
	writeFile(t, fix.discardMaxPath, "1048576\n")
	err = h.ini.Rescan(ctx, testTarget, h.params().Portal)
	if err != nil {
		t.Fatalf("Rescan: %v", err)
	}
	if h.nodes.claimCalls != claimsBefore {
		t.Errorf("Rescan on previously capped device called claimExclusive (%d -> %d)", claimsBefore, h.nodes.claimCalls)
	}
	if got := readFileT(t, filepath.Join(h.root, "class", "scsi_device", fix.hctl, "device", "rescan")); got != "1" {
		t.Errorf("rescan = %q, want 1", got)
	}

	// Verify atomic restoration when kernel reverts mode to disabled during rescan.
	writeFile(t, fix.provModePath, "disabled\n")
	writeFile(t, fix.discardMaxPath, "2147483136\n")
	pre := preRescanUnmapState{wasUnmap: true, discardMaxBytes: 1048576}
	err = h.ini.reconcileShortVPDUnmap(s.SID, fix.lun(), fix.devPath, pre)
	if err != nil {
		t.Fatalf("atomic rescan restore: %v", err)
	}
	if h.nodes.claimCalls != claimsBefore {
		t.Errorf("atomic rescan restore called claimExclusive (%d -> %d)", claimsBefore, h.nodes.claimCalls)
	}
	if got := readFileT(t, fix.provModePath); got != "unmap" {
		t.Errorf("atomic rescan restore provisioning_mode = %q, want unmap", got)
	}
	if got := readFileT(t, fix.discardMaxPath); got != "1048576" {
		t.Errorf("atomic rescan restore discard_max_bytes = %q, want 1048576", got)
	}
}
