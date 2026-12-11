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
	"syscall"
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
	hctl             string
	devPath          string
	rescanPath       string
	provModePath     string
	maxWSBlocksPath  string
	pgb2Path         string
	pgb0Path         string
	lbsPath          string
	granularityPath  string
	discardMaxPath   string
	discardMaxHWPath string
}

func (f sysfsUnmapFixture) lun() lunDevice {
	return lunDevice{HCTL: f.hctl, LUN: 0, Block: "sdb"}
}

func reconcileTest(h *harness, f sysfsUnmapFixture) error {
	return h.ini.reconcileShortVPDUnmap(1, f.lun(), f.devPath, unmapReconcileOpts{unexposed: true})
}

func setupSysfsUnmapFixture(t *testing.T, root string) sysfsUnmapFixture {
	t.Helper()
	return setupSysfsUnmapFixtureForLUN(t, root, 1, 11, 0, "sdb", "8:16")
}

func setupSysfsUnmapFixtureForLUN(
	t *testing.T, root string, sid, host uint32, lun int, block, dev string,
) sysfsUnmapFixture {
	t.Helper()
	hctl := mkSysfsLUN(t, root, sid, host, lun, block, dev)
	devDir := filepath.Join(root, "class", "scsi_device", hctl, "device")
	fix := sysfsUnmapFixture{
		hctl:             hctl,
		devPath:          filepath.Join(root, "dev", block),
		rescanPath:       filepath.Join(devDir, "rescan"),
		provModePath:     filepath.Join(devDir, "scsi_disk", hctl, "provisioning_mode"),
		maxWSBlocksPath:  filepath.Join(devDir, "scsi_disk", hctl, "max_write_same_blocks"),
		pgb2Path:         filepath.Join(devDir, "vpd_pgb2"),
		pgb0Path:         filepath.Join(devDir, "vpd_pgb0"),
		lbsPath:          filepath.Join(devDir, "block", block, "queue", "logical_block_size"),
		granularityPath:  filepath.Join(devDir, "block", block, "queue", "discard_granularity"),
		discardMaxPath:   filepath.Join(devDir, "block", block, "queue", "discard_max_bytes"),
		discardMaxHWPath: filepath.Join(devDir, "block", block, "queue", "discard_max_hw_bytes"),
	}
	writeFile(t, fix.provModePath, "disabled\n")
	writeFile(t, fix.maxWSBlocksPath, "0\n")
	writeBytes(t, fix.pgb2Path, makeVPDPageB2(true))
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 8388607, 1))
	writeFile(t, fix.lbsPath, "512\n")
	writeFile(t, fix.granularityPath, "4096\n")
	writeFile(t, fix.discardMaxPath, "2147483136\n")
	writeFile(t, fix.discardMaxHWPath, "4294966784\n")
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

			err := h.ini.reconcileShortVPDUnmap(1, dev, fix.devPath, unmapReconcileOpts{unexposed: true})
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
	err = enableUnmapProvisioning(h2.ini.fs, fix2.provModePath)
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
	pre := preRescanUnmapState{wasUnmap: true, discardMaxBytes: 1048576, discardMaxHWBytes: 4294966784}
	err = h.ini.reconcileShortVPDUnmap(s.SID, fix.lun(), fix.devPath, unmapReconcileOpts{pre: pre})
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

type simKernelDiscardQueue struct {
	t                 *testing.T
	fix               sysfsUnmapFixture
	lbs               uint64
	granularity       uint64
	preserveUserLimit bool
	legacyWS16        bool
	wsSupported       bool

	hwMaxBytes   uint64
	userMaxBytes uint64
	maxWSBlocks  uint64
	maxObserved  uint64
	rescanWrites int
}

func newSimKernelDiscardQueue(t *testing.T, fix sysfsUnmapFixture, preserveUserLimit bool) *simKernelDiscardQueue {
	t.Helper()
	q := &simKernelDiscardQueue{
		t:                 t,
		fix:               fix,
		lbs:               512,
		granularity:       4096,
		preserveUserLimit: preserveUserLimit,
		legacyWS16:        !preserveUserLimit,
		wsSupported:       true,
	}
	if q.legacyWS16 {
		q.writeLegacyWS16State()
	} else {
		q.writeDisabledState()
	}
	return q
}

func (q *simKernelDiscardQueue) hwUnmapLimit() uint64 {
	return uint64(sdMaxWS16Blocks) * q.lbs
}

func (q *simKernelDiscardQueue) writeDisabledState() {
	q.t.Helper()
	q.hwMaxBytes = 0
	writeFile(q.t, q.fix.provModePath, "disabled\n")
	writeFile(q.t, q.fix.discardMaxPath, "0\n")
	writeFile(q.t, q.fix.discardMaxHWPath, "0\n")
	writeFile(q.t, q.fix.granularityPath, "0\n")
}

func (q *simKernelDiscardQueue) writeLegacyWS16State() {
	q.t.Helper()
	maxBlocks := q.maxWSBlocks
	if maxBlocks == 0 || maxBlocks > sdMaxWS16Blocks {
		maxBlocks = sdMaxWS16Blocks
	}
	q.hwMaxBytes = maxBlocks * q.lbs
	q.userMaxBytes = 0
	q.writeState(provisioningModeWriteSame16, q.hwMaxBytes, q.hwMaxBytes, q.granularity)
}

func (q *simKernelDiscardQueue) writeState(mode string, effective, hw, gran uint64) {
	q.t.Helper()
	writeFile(q.t, q.fix.provModePath, mode+"\n")
	writeFile(q.t, q.fix.discardMaxPath, strconv.FormatUint(effective, 10)+"\n")
	writeFile(q.t, q.fix.discardMaxHWPath, strconv.FormatUint(hw, 10)+"\n")
	writeFile(q.t, q.fix.granularityPath, strconv.FormatUint(gran, 10)+"\n")
	if effective > q.maxObserved {
		q.maxObserved = effective
	}
}

func (q *simKernelDiscardQueue) handleProvModeWrite(value string) error {
	switch value {
	case provisioningModeDisabled:
		q.writeDisabledState()
		return nil
	case provisioningModeUnmap:
		q.hwMaxBytes = q.hwUnmapLimit()
		effective := q.hwMaxBytes
		if q.preserveUserLimit && q.userMaxBytes > 0 && q.userMaxBytes < effective {
			effective = q.userMaxBytes
		} else if !q.preserveUserLimit {
			q.userMaxBytes = 0
		}
		q.writeState(provisioningModeUnmap, effective, q.hwMaxBytes, q.granularity)
		return nil
	default:
		return syscall.EINVAL
	}
}

func (q *simKernelDiscardQueue) handleDiscardMaxWrite(value string) error {
	if q.hwMaxBytes == 0 {
		return syscall.EINVAL
	}
	val, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return syscall.EINVAL
	}
	if val&(q.granularity-1) != 0 {
		return syscall.EINVAL
	}
	q.userMaxBytes = val
	effective := min(q.hwMaxBytes, val)
	writeFile(q.t, q.fix.discardMaxPath, strconv.FormatUint(effective, 10)+"\n")
	if effective > q.maxObserved {
		q.maxObserved = effective
	}
	return nil
}

func (q *simKernelDiscardQueue) handleMaxWSBlocksWrite(value string) error {
	val, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return syscall.EINVAL
	}
	switch {
	case val == 0 || !q.wsSupported:
		q.maxWSBlocks = 0
	case val <= sdMaxWS16Blocks:
		step := max(q.granularity/q.lbs, 1)
		q.maxWSBlocks = val - (val % step)
	}
	writeFile(q.t, q.fix.maxWSBlocksPath, strconv.FormatUint(q.maxWSBlocks, 10)+"\n")
	return nil
}

func (q *simKernelDiscardQueue) handles(path string) bool {
	return path == q.fix.rescanPath ||
		path == q.fix.provModePath ||
		path == q.fix.maxWSBlocksPath ||
		path == q.fix.discardMaxPath
}

func (q *simKernelDiscardQueue) hook(path, value string) error {
	switch path {
	case q.fix.rescanPath:
		q.rescanWrites++
		writeFile(q.t, path, value)
		if q.legacyWS16 {
			q.writeLegacyWS16State()
		} else {
			q.writeDisabledState()
		}
		return nil
	case q.fix.provModePath:
		return q.handleProvModeWrite(value)
	case q.fix.maxWSBlocksPath:
		return q.handleMaxWSBlocksWrite(value)
	case q.fix.discardMaxPath:
		return q.handleDiscardMaxWrite(value)
	default:
		return writeSysfsAttr(path, value)
	}
}

func TestKernelPreservesUserDiscardLimit(t *testing.T) {
	for _, tc := range []struct {
		release string
		want    bool
	}{
		{"5.15.0-100-generic", false},
		{"6.1.120", false},
		{"6.6.80-lts", false},
		{"6.10.14", false},
		{"6.11.0", true},
		{"6.11.0-rc1", true},
		{"6.11-rc1", true},
		{"6.12.5-1-default", true},
		{"7.0.0-1020-azure", true},
		{"", false},
		{"invalid", false},
		{"6", false},
		{"6.x", false},
		{"+6.11.0", false},
	} {
		if got := kernelPreservesUserDiscardLimit(tc.release); got != tc.want {
			t.Errorf("kernelPreservesUserDiscardLimit(%q) = %v, want %v", tc.release, got, tc.want)
		}
	}
}

func TestRescanReconcileShortVPDUnmap_Kernel611PreservesClampAtomically(t *testing.T) {
	h := newHarness(t)
	h.kernelRelease = "7.0.0-1020-azure"
	h.start()
	s, err := h.ini.Login(context.Background(), h.params())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h.root, "class", "scsi_host", "host11", "scan"), "")
	fix := setupSysfsUnmapFixture(t, h.root)
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 2049, 1))
	q := newSimKernelDiscardQueue(t, fix, true)
	h.ini.fs.writeHook = q.hook

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, devErr := h.ini.DeviceForLUN(ctx, s, 0); devErr != nil {
		t.Fatalf("DeviceForLUN: %v", devErr)
	}
	if got := readFileT(t, fix.discardMaxPath); got != "1048576\n" {
		t.Fatalf("after DeviceForLUN discard_max_bytes = %q, want 1048576\\n", got)
	}

	// Reset observed max before Rescan and ensure even with no O_EXCL conflict
	// Rescan restores UNMAP atomically without exposing SD_MAX_WS16_BLOCKS.
	q.maxObserved = 0
	claimsBefore := h.nodes.claimCalls
	if err := h.ini.Rescan(ctx, testTarget, h.params().Portal); err != nil {
		t.Fatalf("Rescan: %v", err)
	}
	if h.nodes.claimCalls != claimsBefore {
		t.Errorf("Rescan called claimExclusive (%d -> %d)", claimsBefore, h.nodes.claimCalls)
	}
	if q.maxObserved > 1048576 {
		t.Errorf("Rescan observed uncapped discard window %d > 1048576", q.maxObserved)
	}
	if got := readFileT(t, fix.provModePath); got != "unmap\n" {
		t.Errorf("after Rescan provisioning_mode = %q, want unmap\\n", got)
	}
	if got := readFileT(t, fix.discardMaxPath); got != "1048576\n" {
		t.Errorf("after Rescan discard_max_bytes = %q, want 1048576\\n", got)
	}
}

func TestDeviceForLUNReconcileShortVPDUnmap_Kernel515Writesame16(t *testing.T) {
	h := newHarness(t)
	h.kernelRelease = "5.15.0-100-generic"
	h.start()
	s, err := h.ini.Login(context.Background(), h.params())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h.root, "class", "scsi_host", "host11", "scan"), "")
	fix := setupSysfsUnmapFixture(t, h.root)
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 2049, 1))
	q := newSimKernelDiscardQueue(t, fix, false)
	h.ini.fs.writeHook = q.hook

	if got := readFileT(t, fix.provModePath); got != "writesame_16\n" {
		t.Fatalf("initial legacy provisioning_mode = %q, want writesame_16\\n", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, devErr := h.ini.DeviceForLUN(ctx, s, 0); devErr != nil {
		t.Fatalf("DeviceForLUN: %v", devErr)
	}
	if h.nodes.claimCalls != 1 {
		t.Errorf("claimCalls = %d, want 1", h.nodes.claimCalls)
	}
	if got := readFileT(t, fix.provModePath); got != "unmap\n" {
		t.Errorf("after DeviceForLUN provisioning_mode = %q, want unmap\\n", got)
	}
	if got := readFileT(t, fix.discardMaxPath); got != "1048576\n" {
		t.Errorf("after DeviceForLUN discard_max_bytes = %q, want 1048576\\n", got)
	}
}

func TestRescanReconcileShortVPDUnmap_Kernel515BoundedRescan(t *testing.T) {
	h := newHarness(t)
	h.kernelRelease = "5.15.0-100-generic"
	h.start()
	s, err := h.ini.Login(context.Background(), h.params())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h.root, "class", "scsi_host", "host11", "scan"), "")
	fix := setupSysfsUnmapFixture(t, h.root)
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 2049, 1))
	q := newSimKernelDiscardQueue(t, fix, false)
	h.ini.fs.writeHook = q.hook

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, devErr := h.ini.DeviceForLUN(ctx, s, 0); devErr != nil {
		t.Fatalf("DeviceForLUN: %v", devErr)
	}
	q.maxObserved = 0
	q.rescanWrites = 0

	if rescanErr := h.ini.RescanLUN(ctx, testTarget, h.params().Portal, 0); rescanErr != nil {
		t.Fatalf("RescanLUN bounded legacy rescan failed: %v", rescanErr)
	}
	if q.rescanWrites != 1 {
		t.Errorf("rescanWrites = %d, want 1", q.rescanWrites)
	}
	if q.maxObserved > 1048576 {
		t.Errorf("bounded legacy rescan exposed discard limit %d > 1048576", q.maxObserved)
	}
	if got := readFileT(t, fix.provModePath); got != "disabled\n" {
		t.Errorf("after bounded legacy rescan provisioning_mode = %q, want disabled\\n", got)
	}
	if got := readFileT(t, fix.discardMaxPath); got != "0\n" {
		t.Errorf("after bounded legacy rescan discard_max_bytes = %q, want 0\\n", got)
	}
	if got := readFileT(t, fix.maxWSBlocksPath); got != "0\n" {
		t.Errorf("restored max_write_same_blocks = %q, want 0\\n", got)
	}
}

func TestRescanReconcileShortVPDUnmap_Kernel515RefusesUnboundedWS(t *testing.T) {
	h := newHarness(t)
	h.kernelRelease = "5.15.0-100-generic"
	h.start()
	s, err := h.ini.Login(context.Background(), h.params())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h.root, "class", "scsi_host", "host11", "scan"), "")
	fix := setupSysfsUnmapFixture(t, h.root)
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 2049, 1))
	q := newSimKernelDiscardQueue(t, fix, false)
	q.wsSupported = false
	h.ini.fs.writeHook = q.hook

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, devErr := h.ini.DeviceForLUN(ctx, s, 0); devErr != nil {
		t.Fatalf("DeviceForLUN: %v", devErr)
	}
	q.maxObserved = 0
	q.rescanWrites = 0

	rescanErr := h.ini.RescanLUN(ctx, testTarget, h.params().Portal, 0)
	if rescanErr == nil || !strings.Contains(rescanErr.Error(), "refuse online rescan") {
		t.Fatalf("RescanLUN err = %v, want refuse online rescan", rescanErr)
	}
	if q.rescanWrites != 0 {
		t.Errorf("rescanWrites = %d, want 0 (must refuse before writing rescan=1)", q.rescanWrites)
	}
	if q.maxObserved != 0 {
		t.Errorf("maxObserved = %d, want 0", q.maxObserved)
	}
	if got := readFileT(t, fix.provModePath); got != "unmap\n" {
		t.Errorf("provisioning_mode = %q, want unmap\\n", got)
	}
	if got := readFileT(t, fix.discardMaxPath); got != "1048576\n" {
		t.Errorf("discard_max_bytes = %q, want 1048576\\n", got)
	}
}

func TestRescanReconcileShortVPDUnmap_Kernel515AllowsLargeTargetLimit(t *testing.T) {
	h := newHarness(t)
	h.kernelRelease = "5.15.0-100-generic"
	h.start()
	s, err := h.ini.Login(context.Background(), h.params())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h.root, "class", "scsi_host", "host11", "scan"), "")
	fix := setupSysfsUnmapFixture(t, h.root)
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, sdMaxWS16Blocks, 1))
	q := newSimKernelDiscardQueue(t, fix, false)
	h.ini.fs.writeHook = q.hook

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, devErr := h.ini.DeviceForLUN(ctx, s, 0); devErr != nil {
		t.Fatalf("DeviceForLUN: %v", devErr)
	}
	q.rescanWrites = 0
	claimsBefore := h.nodes.claimCalls

	if rescanErr := h.ini.RescanLUN(ctx, testTarget, h.params().Portal, 0); rescanErr != nil {
		t.Fatalf("RescanLUN large target limit on Linux 5.15: %v", rescanErr)
	}
	if q.rescanWrites != 1 {
		t.Errorf("rescanWrites = %d, want 1", q.rescanWrites)
	}
	if h.nodes.claimCalls != claimsBefore {
		t.Errorf("RescanLUN called claimExclusive (%d -> %d)", claimsBefore, h.nodes.claimCalls)
	}
	if got := readFileT(t, fix.provModePath); got != "unmap\n" {
		t.Errorf("after RescanLUN provisioning_mode = %q, want unmap\\n", got)
	}
	if got := readFileT(t, fix.discardMaxPath); got != "4294966784\n" {
		t.Errorf("after RescanLUN discard_max_bytes = %q, want 4294966784\\n", got)
	}
}

func TestRescanLUN_IsolatesUnrelatedShortVPDLUNOnKernel515(t *testing.T) {
	h := newHarness(t)
	h.kernelRelease = "5.15.0-100-generic"
	h.start()
	s, err := h.ini.Login(context.Background(), h.params())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h.root, "class", "scsi_host", "host11", "scan"), "")
	fix0 := setupSysfsUnmapFixtureForLUN(t, h.root, 1, 11, 0, "sdb", "8:16")
	writeBytes(t, fix0.pgb0Path, makeVPDPageB0(64, 60, 2049, 1))
	fix1 := setupSysfsUnmapFixtureForLUN(t, h.root, 1, 11, 1, "sdc", "8:32")
	writeBytes(t, fix1.pgb0Path, makeVPDPageB0(44, 40, 2049, 1))

	q0 := newSimKernelDiscardQueue(t, fix0, false)
	q1 := newSimKernelDiscardQueue(t, fix1, false)
	q1.wsSupported = false
	h.ini.fs.writeHook = func(path, value string) error {
		switch {
		case q0.handles(path):
			return q0.hook(path, value)
		case q1.handles(path):
			return q1.hook(path, value)
		default:
			return writeSysfsAttr(path, value)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, devErr := h.ini.DeviceForLUN(ctx, s, 0); devErr != nil {
		t.Fatalf("DeviceForLUN lun 0: %v", devErr)
	}
	if _, devErr := h.ini.DeviceForLUN(ctx, s, 1); devErr != nil {
		t.Fatalf("DeviceForLUN lun 1: %v", devErr)
	}
	q0.rescanWrites, q1.rescanWrites, q1.maxObserved = 0, 0, 0

	// Expanding LUN 0 must succeed without touching LUN 1.
	if rescanErr := h.ini.RescanLUN(ctx, testTarget, h.params().Portal, 0); rescanErr != nil {
		t.Fatalf("RescanLUN(0) failed because of sibling LUN 1: %v", rescanErr)
	}
	if q0.rescanWrites != 1 {
		t.Errorf("LUN 0 rescanWrites = %d, want 1", q0.rescanWrites)
	}
	if q1.rescanWrites != 0 || q1.maxObserved != 0 {
		t.Errorf("LUN 1 was touched during RescanLUN(0): writes=%d maxObserved=%d", q1.rescanWrites, q1.maxObserved)
	}

	// Expanding LUN 1 directly is still refused before writing rescan=1.
	rescanErr1 := h.ini.RescanLUN(ctx, testTarget, h.params().Portal, 1)
	if rescanErr1 == nil || !strings.Contains(rescanErr1.Error(), "refuse online rescan") {
		t.Fatalf("RescanLUN(1) err = %v, want refuse online rescan", rescanErr1)
	}
	if q1.rescanWrites != 0 {
		t.Errorf("LUN 1 rescanWrites = %d, want 0", q1.rescanWrites)
	}
	if got := readFileT(t, fix1.provModePath); got != "unmap\n" {
		t.Errorf("LUN 1 provisioning_mode = %q, want unmap\\n", got)
	}
	if got := readFileT(t, fix1.discardMaxPath); got != "1048576\n" {
		t.Errorf("LUN 1 discard_max_bytes = %q, want 1048576\\n", got)
	}
}

func TestRescanReconcileShortVPDUnmap_Kernel515AllowsFullVPD(t *testing.T) {
	h := newHarness(t)
	h.kernelRelease = "5.15.0-100-generic"
	h.start()
	s, err := h.ini.Login(context.Background(), h.params())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h.root, "class", "scsi_host", "host11", "scan"), "")
	fix := setupSysfsUnmapFixture(t, h.root)
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(64, 60, 2049, 1))
	q := newSimKernelDiscardQueue(t, fix, false)
	h.ini.fs.writeHook = q.hook

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, devErr := h.ini.DeviceForLUN(ctx, s, 0); devErr != nil {
		t.Fatalf("DeviceForLUN: %v", devErr)
	}
	q.rescanWrites = 0
	if err := h.ini.Rescan(ctx, testTarget, h.params().Portal); err != nil {
		t.Fatalf("Rescan full VPD: %v", err)
	}
	if q.rescanWrites != 1 {
		t.Errorf("rescanWrites = %d, want 1", q.rescanWrites)
	}
}

type devForLUNResult struct {
	path string
	err  error
}

func TestDeviceForLUNReconcileShortVPDUnmap_SerializesConcurrentCallers(t *testing.T) {
	h := newHarness(t)
	h.kernelRelease = "7.0.0-test"
	h.start()
	s, err := h.ini.Login(context.Background(), h.params())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h.root, "class", "scsi_host", "host11", "scan"), "")
	fix := setupSysfsUnmapFixture(t, h.root)
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, 2049, 1))
	q := newSimKernelDiscardQueue(t, fix, true)

	enteredUnmap := make(chan struct{})
	releaseClamp := make(chan struct{})
	h.ini.fs.writeHook = func(path, value string) error {
		hookErr := q.hook(path, value)
		if hookErr == nil && path == fix.provModePath && value == provisioningModeUnmap {
			close(enteredUnmap)
			<-releaseClamp
		}
		return hookErr
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res1Ch := make(chan devForLUNResult, 1)
	go func() {
		p, e := h.ini.DeviceForLUN(ctx, s, 0)
		res1Ch <- devForLUNResult{path: p, err: e}
	}()

	<-enteredUnmap
	res2Ch := make(chan devForLUNResult, 1)
	go func() {
		p, e := h.ini.DeviceForLUN(ctx, s, 0)
		res2Ch <- devForLUNResult{path: p, err: e}
	}()

	// G2 must block until G1 finishes clamping discard_max_bytes and releasing O_EXCL.
	select {
	case r2 := <-res2Ch:
		close(releaseClamp)
		t.Fatalf("concurrent DeviceForLUN returned early before clamp finished: %+v", r2)
	case <-time.After(40 * time.Millisecond):
	}

	close(releaseClamp)
	r1 := <-res1Ch
	r2 := <-res2Ch
	if r1.err != nil || r2.err != nil {
		t.Fatalf("DeviceForLUN errors: r1=%v r2=%v", r1.err, r2.err)
	}
	wantPath := filepath.Join(h.dev, "sdb")
	if r1.path != wantPath || r2.path != wantPath {
		t.Errorf("paths = (%q, %q), want %q", r1.path, r2.path, wantPath)
	}
	if h.nodes.claimCalls != 1 {
		t.Errorf("claimCalls = %d, want 1", h.nodes.claimCalls)
	}
	if got := readFileT(t, fix.discardMaxPath); got != "1048576\n" {
		t.Errorf("discard_max_bytes = %q, want 1048576\\n", got)
	}
}

func TestReconcileShortVPDUnmap_SkipsAdoptedOrExposedEvenWithoutOEXCL(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Case 1: Adopted session (could already have an O_RDWR raw-block consumer
	// from before plugin restart): DeviceForLUN must skip rather than relying on O_EXCL.
	h1 := newHarness(t)
	h1.kern.adoptExisting(3, 13, testTarget, testInitiator, sessionStateLoggedIn, connStateUp, h1.params().Portal)
	h1.start()
	s1, err := h1.ini.FindSession(testTarget, h1.params().Portal)
	if err != nil || s1 == nil {
		t.Fatalf("FindSession adopted: %+v, %v", s1, err)
	}
	hctl1 := mkSysfsLUN(t, h1.root, 3, 13, 0, "sdc", "8:32")
	devDir1 := filepath.Join(h1.root, "class", "scsi_device", hctl1, "device")
	provMode1 := filepath.Join(devDir1, "scsi_disk", hctl1, "provisioning_mode")
	writeFile(t, filepath.Join(h1.root, "class", "scsi_host", "host13", "scan"), "")
	writeFile(t, provMode1, "disabled\n")
	writeBytes(t, filepath.Join(devDir1, "vpd_pgb2"), makeVPDPageB2(true))
	writeBytes(t, filepath.Join(devDir1, "vpd_pgb0"), makeVPDPageB0(44, 40, 2049, 1))
	writeFile(t, filepath.Join(devDir1, "block", "sdc", "queue", "logical_block_size"), "512\n")
	writeFile(t, filepath.Join(devDir1, "block", "sdc", "queue", "discard_granularity"), "4096\n")
	writeFile(t, filepath.Join(devDir1, "block", "sdc", "queue", "discard_max_bytes"), "0\n")
	writeFile(t, filepath.Join(devDir1, "block", "sdc", "queue", "discard_max_hw_bytes"), "0\n")

	if _, devErr := h1.ini.DeviceForLUN(ctx, s1, 0); devErr != nil {
		t.Fatalf("adopted DeviceForLUN: %v", devErr)
	}
	if h1.nodes.claimCalls != 0 {
		t.Errorf("adopted DeviceForLUN called claimExclusive %d times, want 0", h1.nodes.claimCalls)
	}
	if got := readFileT(t, provMode1); got != "disabled\n" {
		t.Errorf("adopted DeviceForLUN provisioning_mode = %q, want disabled\\n", got)
	}

	// Case 2: Second DeviceForLUN after the LUN was already exposed must skip
	// without calling claimExclusive even if provisioning_mode reverted to disabled.
	h2 := newHarness(t)
	h2.start()
	s2, err := h2.ini.Login(ctx, h2.params())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h2.root, "class", "scsi_host", "host11", "scan"), "")
	fix2 := setupSysfsUnmapFixture(t, h2.root)
	writeBytes(t, fix2.pgb0Path, makeVPDPageB0(44, 40, 2049, 1))
	if _, devErr := h2.ini.DeviceForLUN(ctx, s2, 0); devErr != nil {
		t.Fatalf("first DeviceForLUN: %v", devErr)
	}
	writeFile(t, fix2.provModePath, "disabled\n")
	claimsAfterFirst := h2.nodes.claimCalls
	if _, devErr := h2.ini.DeviceForLUN(ctx, s2, 0); devErr != nil {
		t.Fatalf("second DeviceForLUN: %v", devErr)
	}
	if h2.nodes.claimCalls != claimsAfterFirst {
		t.Errorf("second DeviceForLUN called claimExclusive (%d -> %d)", claimsAfterFirst, h2.nodes.claimCalls)
	}
	if got := readFileT(t, fix2.provModePath); got != "disabled\n" {
		t.Errorf("second DeviceForLUN provisioning_mode = %q, want disabled\\n", got)
	}
}

type rescanWithoutProvenClampCase struct {
	name              string
	preMaxBytes       string
	preMaxHWBytes     string
	targetMaxUnmapLBA uint32
}

func runSkipsWithoutProvenUserClampCase(t *testing.T, tc rescanWithoutProvenClampCase) {
	t.Helper()
	h := newHarness(t)
	h.kernelRelease = "7.0.0-1020-azure"
	h.start()
	if _, err := h.ini.Login(context.Background(), h.params()); err != nil {
		t.Fatal(err)
	}
	fix := setupSysfsUnmapFixture(t, h.root)
	writeBytes(t, fix.pgb0Path, makeVPDPageB0(44, 40, tc.targetMaxUnmapLBA, 1))
	writeFile(t, fix.provModePath, "unmap\n")
	writeFile(t, fix.discardMaxPath, tc.preMaxBytes)
	if tc.preMaxHWBytes == "" {
		if err := os.Remove(fix.discardMaxHWPath); err != nil {
			t.Fatal(err)
		}
	} else {
		writeFile(t, fix.discardMaxHWPath, tc.preMaxHWBytes)
	}
	// Simulate rescan resetting provisioning_mode to disabled on write.
	h.ini.fs.writeHook = func(path, value string) error {
		if path == fix.rescanPath {
			writeFile(t, path, value)
			writeFile(t, fix.provModePath, "disabled\n")
			writeFile(t, fix.discardMaxPath, "0\n")
			return nil
		}
		return writeSysfsAttr(path, value)
	}

	if err := h.ini.Rescan(context.Background(), testTarget, h.params().Portal); err != nil {
		t.Fatalf("Rescan: %v", err)
	}
	if h.nodes.claimCalls != 0 {
		t.Errorf("claimCalls = %d, want 0", h.nodes.claimCalls)
	}
	if got := readFileT(t, fix.provModePath); got != "disabled\n" {
		t.Errorf("provisioning_mode = %q, want disabled\\n", got)
	}
}

func TestRescanReconcileShortVPDUnmap_SkipsWithoutProvenUserClamp(t *testing.T) {
	for _, tc := range []rescanWithoutProvenClampCase{
		{
			name:              "discard_max_bytes equals hw limit (no proven user clamp)",
			preMaxBytes:       "4294966784\n",
			preMaxHWBytes:     "4294966784\n",
			targetMaxUnmapLBA: 2049,
		},
		{
			name:              "target unmap limit shrank below pre-rescan clamp",
			preMaxBytes:       "2097152\n",
			preMaxHWBytes:     "4294966784\n",
			targetMaxUnmapLBA: 2049, // Target limit is 1049088 bytes, smaller than 2097152.
		},
		{
			name:              "missing discard_max_hw_bytes",
			preMaxBytes:       "1048576\n",
			preMaxHWBytes:     "",
			targetMaxUnmapLBA: 2049,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runSkipsWithoutProvenUserClampCase(t, tc)
		})
	}
}
