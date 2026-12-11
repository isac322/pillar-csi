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
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"strconv"
	"strings"
)

const (
	vpdPageBlockLimits         = 0xb0
	vpdPageBlockProvisioning   = 0xb2
	vpdBlockLimitsMinShortLen  = 44
	vpdBlockLimitsFullLen      = 64
	vpdBlockProvisioningMinLen = 8
	vpdBlockProvisioningTPUBit = 0x80

	// Constant sdMaxWS16Blocks matches SD_MAX_WS16_BLOCKS in Linux
	// drivers/scsi/sd.h, which sd_config_discard() falls back to for
	// SD_LBP_UNMAP when a truncated VPD 0xB0 page leaves
	// sdkp->max_unmap_blocks at 0.
	sdMaxWS16Blocks = 0x7fffff

	// Linux 6.11 (commit 804e498e0496) converted drivers/scsi/sd.c
	// provisioning_mode_store() and sd_revalidate_disk() to atomic queue limit
	// updates while preserving q->limits.max_user_discard_sectors. Earlier
	// kernels overwrite max_discard_sectors on provisioning_mode writes.
	minAtomicDiscardKernelMajor = 6
	minAtomicDiscardKernelMinor = 11

	provisioningModeDisabled    = "disabled"
	provisioningModeWriteSame16 = "writesame_16"
	provisioningModeUnmap       = "unmap"
	minLogicalBlockSize         = 512
)

func parseASCIIDigits(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	v := 0
	for i := range len(s) {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		if v > (math.MaxInt-int(c-'0'))/10 {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	return v, true
}

// kernelPreservesUserDiscardLimit reports whether uname release rel is at
// least Linux 6.11, where sd_config_discard() commits limits atomically under
// queue freeze without clobbering q->limits.max_user_discard_sectors. Unparseable
// releases fail closed (false).
func kernelPreservesUserDiscardLimit(release string) bool {
	majStr, rest, found := strings.Cut(release, ".")
	if !found {
		return false
	}
	major, ok := parseASCIIDigits(majStr)
	if !ok {
		return false
	}
	minStr, _, hasPatch := strings.Cut(rest, ".")
	var minor int
	if hasPatch {
		minor, ok = parseASCIIDigits(minStr)
	} else {
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i < len(rest) && rest[i] != '-' && rest[i] != '+' {
			return false
		}
		minor, ok = parseASCIIDigits(rest[:i])
	}
	if !ok {
		return false
	}
	return major > minAtomicDiscardKernelMajor ||
		(major == minAtomicDiscardKernelMajor && minor >= minAtomicDiscardKernelMinor)
}

func (i *Initiator) preservesUserDiscardLimit() bool {
	if i.deps.kernelRelease == nil {
		return false
	}
	rel, err := i.deps.kernelRelease()
	if err != nil {
		return false
	}
	return kernelPreservesUserDiscardLimit(rel)
}

// vpdPageB2SupportsUnmap reports whether raw Logical Block Provisioning VPD page
// (0xB2) advertises UNMAP support via the LBPU bit (byte 5, bit 7).
func vpdPageB2SupportsUnmap(raw []byte) bool {
	return len(raw) >= vpdBlockProvisioningMinLen &&
		raw[1] == vpdPageBlockProvisioning &&
		(raw[5]&vpdBlockProvisioningTPUBit) != 0
}

// parseShortBlockLimitsUnmap extracts MAXIMUM UNMAP LBA COUNT from a truncated
// Block Limits VPD page (0xB0) whose total length lies in [44, 64) bytes.
//
// Linux 6.19–7.0.0 LIO (commit 710ad826e300, fixed in aa4c3f7f1c68) emits a
// 44-byte page (page length 40) when thin provisioning is enabled on a backend
// without atomic writes. The initiator's sd_read_block_limits() requires at
// least 64 bytes before reading bytes 20..27, leaving max_unmap_blocks at 0 and
// provisioning_mode disabled. Full (>=64-byte) pages are already handled by the
// kernel, so this parser returns ok=false for them.
func parseShortBlockLimitsUnmap(raw []byte) (maxUnmapLBA uint32, ok bool) {
	if len(raw) < vpdBlockLimitsMinShortLen || len(raw) >= vpdBlockLimitsFullLen {
		return 0, false
	}
	if raw[1] != vpdPageBlockLimits {
		return 0, false
	}
	pageLen := int(binary.BigEndian.Uint16(raw[2:4]))
	if pageLen+4 < vpdBlockLimitsMinShortLen || pageLen+4 > len(raw) {
		return 0, false
	}
	maxLBA := binary.BigEndian.Uint32(raw[20:24])
	maxDesc := binary.BigEndian.Uint32(raw[24:28])
	if maxLBA == 0 || maxDesc == 0 {
		return 0, false
	}
	return maxLBA, true
}

func mulBlocksClampMax(lba uint32, logicalBlockSize uint64) uint64 {
	if logicalBlockSize == 0 {
		return 0
	}
	if uint64(lba) > math.MaxUint64/logicalBlockSize {
		return math.MaxUint64
	}
	return uint64(lba) * logicalBlockSize
}

// computeAlignedDiscardMaxBytes clamps the target's UNMAP LBA limit against
// currentMaxBytes and rounds down to a multiple of max(granularity, 512),
// matching blk-sysfs queue_max_discard_sectors_store() requirements.
func computeAlignedDiscardMaxBytes(maxUnmapLBA uint32, logicalBlockSize, currentMaxBytes, granularity uint64) uint64 {
	targetMaxBytes := mulBlocksClampMax(maxUnmapLBA, logicalBlockSize)
	if targetMaxBytes == 0 {
		return 0
	}
	want := min(targetMaxBytes, currentMaxBytes)
	align := max(granularity, uint64(minLogicalBlockSize))
	return want - (want % align)
}

func (f sysfs) scsiDeviceAttrPath(hctl string, elem ...string) string {
	parts := make([]string, 0, 4+len(elem))
	parts = append(parts, "class", "scsi_device", hctl, "device")
	parts = append(parts, elem...)
	return f.path(parts...)
}

func readRawSysfs(path string) ([]byte, error) {
	b, err := os.ReadFile(path) //nolint:gosec // sysfs path built from kernel ids
	if err != nil {
		return nil, fmt.Errorf("read sysfs %s: %w", path, err)
	}
	return b, nil
}

func readUint64Sysfs(path string) (uint64, error) {
	s, err := readTrimmed(path)
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", path, err)
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s=%q: %w", path, s, err)
	}
	return v, nil
}

func writeSysfsAttr(path, value string) error {
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0) //nolint:gosec // sysfs attribute
	if err != nil {
		return fmt.Errorf("write %q to %s: %w", value, path, err)
	}
	_, writeErr := fh.WriteString(value)
	closeErr := fh.Close()
	err = errors.Join(writeErr, closeErr)
	if err != nil {
		return fmt.Errorf("write %q to %s: %w", value, path, err)
	}
	return nil
}

func rollbackProvisioningDisabled(f sysfs, provModePath string, cause error) error {
	rbErr := f.writeAttrTrunc(provModePath, provisioningModeDisabled)
	if rbErr != nil {
		return fmt.Errorf("%w (rollback %s to %q: %w)", cause, provModePath, provisioningModeDisabled, rbErr)
	}
	return cause
}

type preRescanUnmapState struct {
	wasUnmap          bool
	discardMaxBytes   uint64
	discardMaxHWBytes uint64
}

func (p preRescanUnmapState) hasActiveUserClamp(targetMaxBytes uint64) bool {
	return p.wasUnmap &&
		p.discardMaxBytes > 0 &&
		p.discardMaxHWBytes > 0 &&
		p.discardMaxBytes < p.discardMaxHWBytes &&
		p.discardMaxBytes <= targetMaxBytes
}

// readPreRescanUnmapState snapshots provisioning_mode, discard_max_bytes, and
// discard_max_hw_bytes before a SCSI device rescan resets provisioning_mode. A
// strict discard_max_bytes < discard_max_hw_bytes proves a user discard clamp
// was active in q->limits.max_user_discard_sectors.
func readPreRescanUnmapState(f sysfs, d lunDevice) preRescanUnmapState {
	if d.Block == "" {
		return preRescanUnmapState{}
	}
	mode, err := readTrimmed(f.scsiDeviceAttrPath(d.HCTL, "scsi_disk", d.HCTL, "provisioning_mode"))
	if err != nil || mode != provisioningModeUnmap {
		return preRescanUnmapState{}
	}
	maxBytes, err := readUint64Sysfs(f.scsiDeviceAttrPath(d.HCTL, "block", d.Block, "queue", "discard_max_bytes"))
	if err != nil || maxBytes == 0 {
		return preRescanUnmapState{}
	}
	maxHWBytes, err := readUint64Sysfs(f.scsiDeviceAttrPath(d.HCTL, "block", d.Block, "queue", "discard_max_hw_bytes"))
	if err != nil || maxHWBytes == 0 {
		return preRescanUnmapState{}
	}
	return preRescanUnmapState{
		wasUnmap:          true,
		discardMaxBytes:   maxBytes,
		discardMaxHWBytes: maxHWBytes,
	}
}

type unmapReconcileOpts struct {
	unexposed bool
	pre       preRescanUnmapState
}

type shortVPDUnmapSpec struct {
	provModePath     string
	vpdLen           int
	maxUnmapLBA      uint32
	logicalBlockSize uint64
	alreadyUnmap     bool
}

func (s shortVPDUnmapSpec) targetMaxBytes() uint64 {
	return mulBlocksClampMax(s.maxUnmapLBA, s.logicalBlockSize)
}

func readShortVPDUnmapSpec(f sysfs, d lunDevice) (shortVPDUnmapSpec, bool, error) {
	if d.Block == "" {
		return shortVPDUnmapSpec{}, false, nil
	}

	provModePath := f.scsiDeviceAttrPath(d.HCTL, "scsi_disk", d.HCTL, "provisioning_mode")
	mode, err := readTrimmed(provModePath)
	if errors.Is(err, fs.ErrNotExist) {
		return shortVPDUnmapSpec{}, false, nil
	}
	if err != nil {
		return shortVPDUnmapSpec{}, false, fmt.Errorf("read %s: %w", provModePath, err)
	}
	alreadyUnmap := mode == provisioningModeUnmap
	if mode != provisioningModeDisabled && mode != provisioningModeWriteSame16 && !alreadyUnmap {
		return shortVPDUnmapSpec{}, false, nil
	}

	pgb2, err := readRawSysfs(f.scsiDeviceAttrPath(d.HCTL, "vpd_pgb2"))
	if errors.Is(err, fs.ErrNotExist) {
		return shortVPDUnmapSpec{}, false, nil
	}
	if err != nil {
		return shortVPDUnmapSpec{}, false, err
	}
	if !vpdPageB2SupportsUnmap(pgb2) {
		return shortVPDUnmapSpec{}, false, nil
	}

	pgb0, err := readRawSysfs(f.scsiDeviceAttrPath(d.HCTL, "vpd_pgb0"))
	if errors.Is(err, fs.ErrNotExist) {
		return shortVPDUnmapSpec{}, false, nil
	}
	if err != nil {
		return shortVPDUnmapSpec{}, false, err
	}
	maxUnmapLBA, ok := parseShortBlockLimitsUnmap(pgb0)
	if !ok {
		return shortVPDUnmapSpec{}, false, nil
	}

	lbsPath := f.scsiDeviceAttrPath(d.HCTL, "block", d.Block, "queue", "logical_block_size")
	logicalBlockSize, err := readUint64Sysfs(lbsPath)
	if err != nil {
		return shortVPDUnmapSpec{}, false, err
	}
	if logicalBlockSize < minLogicalBlockSize {
		return shortVPDUnmapSpec{}, false, fmt.Errorf(
			"invalid logical block size %d in %s (want >= %d)", logicalBlockSize, lbsPath, minLogicalBlockSize,
		)
	}

	return shortVPDUnmapSpec{
		provModePath:     provModePath,
		vpdLen:           len(pgb0),
		maxUnmapLBA:      maxUnmapLBA,
		logicalBlockSize: logicalBlockSize,
		alreadyUnmap:     alreadyUnmap,
	}, true, nil
}

func enableUnmapProvisioning(f sysfs, provModePath string) error {
	err := f.writeAttrTrunc(provModePath, provisioningModeUnmap)
	if err != nil {
		return err
	}
	gotMode, err := readTrimmed(provModePath)
	if err != nil {
		return rollbackProvisioningDisabled(
			f, provModePath,
			fmt.Errorf("verify %s after write %q: %w", provModePath, provisioningModeUnmap, err),
		)
	}
	if gotMode != provisioningModeUnmap {
		return rollbackProvisioningDisabled(
			f, provModePath,
			fmt.Errorf("verify %s after write %q: got %q", provModePath, provisioningModeUnmap, gotMode),
		)
	}
	return nil
}

func applyUnmapDiscardLimit(f sysfs, d lunDevice, spec shortVPDUnmapSpec) (maxBytes uint64, clamped bool, err error) {
	discardMaxPath := f.scsiDeviceAttrPath(d.HCTL, "block", d.Block, "queue", "discard_max_bytes")
	currentMaxBytes, err := readUint64Sysfs(discardMaxPath)
	if err != nil {
		return 0, false, rollbackProvisioningDisabled(f, spec.provModePath, err)
	}
	if currentMaxBytes == 0 {
		return 0, false, rollbackProvisioningDisabled(
			f, spec.provModePath,
			fmt.Errorf("verify %s after enabling unmap on %s (%s): got 0", discardMaxPath, d.Block, d.HCTL),
		)
	}

	if spec.targetMaxBytes() >= currentMaxBytes {
		return currentMaxBytes, false, nil
	}

	granularityPath := f.scsiDeviceAttrPath(d.HCTL, "block", d.Block, "queue", "discard_granularity")
	granularity, err := readUint64Sysfs(granularityPath)
	if err != nil {
		return 0, false, rollbackProvisioningDisabled(f, spec.provModePath, err)
	}

	want := computeAlignedDiscardMaxBytes(spec.maxUnmapLBA, spec.logicalBlockSize, currentMaxBytes, granularity)
	if want == 0 {
		return 0, false, rollbackProvisioningDisabled(
			f, spec.provModePath,
			fmt.Errorf("computed aligned discard_max_bytes is 0 for %s (%s): max_unmap_lba=%d lbs=%d current=%d granularity=%d",
				d.Block, d.HCTL, spec.maxUnmapLBA, spec.logicalBlockSize, currentMaxBytes, granularity),
		)
	}
	if want >= currentMaxBytes {
		return currentMaxBytes, false, nil
	}

	wantStr := strconv.FormatUint(want, 10)
	err = f.writeAttrTrunc(discardMaxPath, wantStr)
	if err != nil {
		return 0, false, rollbackProvisioningDisabled(f, spec.provModePath, err)
	}
	gotMaxBytes, err := readUint64Sysfs(discardMaxPath)
	if err != nil {
		return 0, false, rollbackProvisioningDisabled(
			f, spec.provModePath,
			fmt.Errorf("verify %s after write %s: %w", discardMaxPath, wantStr, err),
		)
	}
	if gotMaxBytes == 0 || gotMaxBytes > want {
		return 0, false, rollbackProvisioningDisabled(
			f, spec.provModePath,
			fmt.Errorf("verify %s after write %s: got %d", discardMaxPath, wantStr, gotMaxBytes),
		)
	}
	return gotMaxBytes, true, nil
}

func acquireUnmapClaim(
	i *Initiator, devPath string, spec shortVPDUnmapSpec, opts unmapReconcileOpts,
) (release func() error, skipReason string, err error) {
	// Path 1 (atomic): the target limit is at least SD_MAX_WS16_BLOCKS (so the
	// kernel default never exceeds it), or Linux >= 6.11 preserves an active
	// user discard clamp atomically under queue freeze across provisioning_mode
	// restoration.
	atomicSafe := spec.maxUnmapLBA >= sdMaxWS16Blocks ||
		(i.preservesUserDiscardLimit() && opts.pre.hasActiveUserClamp(spec.targetMaxBytes()))
	if atomicSafe {
		return nil, "", nil
	}
	// Path 3 (already exposed / non-atomic): rescan, adopted sessions, or
	// previously returned LUNs may have an active raw-block consumer using a
	// non-exclusive open(O_RDWR), which O_EXCL does not block. Skip rather than
	// opening an uncapped discard window.
	if !opts.unexposed {
		return nil, "device may have active consumers and kernel does not guarantee atomic discard clamp", nil
	}
	// Path 2 (initial attach before DeviceForLUN returns the path): take O_EXCL
	// as defense-in-depth while enabling UNMAP and clamping discard_max_bytes.
	release, busy, err := i.deps.devNodes.claimExclusive(devPath)
	if err != nil {
		return nil, "", err
	}
	if busy {
		return nil, "device is held exclusively", nil
	}
	return release, "", nil
}

func enableAndClampShortVPDUnmap(
	i *Initiator, sid int, d lunDevice, devPath string, spec shortVPDUnmapSpec, opts unmapReconcileOpts,
) error {
	release, skipReason, err := acquireUnmapClaim(i, devPath, spec, opts)
	if err != nil {
		return err
	}
	if skipReason != "" {
		i.log.Info("skipping iSCSI UNMAP reconciliation to avoid an uncapped discard window",
			"reason", skipReason, "sid", sid, "hctl", d.HCTL, "block", d.Block,
			"dev_path", devPath, "max_unmap_lba", spec.maxUnmapLBA, "unexposed", opts.unexposed)
		return nil
	}

	err = enableUnmapProvisioning(i.fs, spec.provModePath)
	var effectiveMaxBytes uint64
	if err == nil {
		effectiveMaxBytes, _, err = applyUnmapDiscardLimit(i.fs, d, spec)
	}
	if release != nil {
		relErr := release()
		if relErr != nil {
			if err != nil {
				return fmt.Errorf("%w (%w)", err, relErr)
			}
			return relErr
		}
	}
	if err != nil {
		return err
	}
	i.log.Info("enabled iSCSI UNMAP for target with truncated Block Limits VPD page",
		"sid", sid, "hctl", d.HCTL, "block", d.Block,
		"vpd_pgb0_len", spec.vpdLen, "max_unmap_lba", spec.maxUnmapLBA, "discard_max_bytes", effectiveMaxBytes)
	return nil
}

func restoreWriteSameBlocks(f sysfs, wsPath string, origWS uint64) error {
	origStr := strconv.FormatUint(origWS, 10)
	err := f.writeAttrTrunc(wsPath, origStr)
	if err != nil {
		return err
	}
	got, err := readUint64Sysfs(wsPath)
	if err != nil {
		return fmt.Errorf("verify %s after restore %s: %w", wsPath, origStr, err)
	}
	if got != origWS {
		return fmt.Errorf("verify %s after restore %s: got %d", wsPath, origStr, got)
	}
	return nil
}

func disableProvisioningMode(f sysfs, provModePath string) error {
	err := f.writeAttrTrunc(provModePath, provisioningModeDisabled)
	if err != nil {
		return err
	}
	got, err := readTrimmed(provModePath)
	if err != nil {
		return fmt.Errorf("verify %s after write %q: %w", provModePath, provisioningModeDisabled, err)
	}
	if got != provisioningModeDisabled {
		return fmt.Errorf("verify %s after write %q: got %q", provModePath, provisioningModeDisabled, got)
	}
	return nil
}

func applyWriteSameBound(f sysfs, wsPath string, origWS uint64, maxUnmapLBA uint32) error {
	wantStr := strconv.FormatUint(uint64(maxUnmapLBA), 10)
	err := f.writeAttrTrunc(wsPath, wantStr)
	if err != nil {
		return err
	}
	gotWS, readErr := readUint64Sysfs(wsPath)
	if readErr == nil && gotWS > 0 && gotWS <= uint64(maxUnmapLBA) {
		return nil
	}
	rbErr := restoreWriteSameBlocks(f, wsPath, origWS)
	if readErr != nil {
		return errors.Join( //nolint:wrapcheck // operands are wrapped/annotated
			fmt.Errorf("verify %s after write %s: %w", wsPath, wantStr, readErr),
			rbErr,
		)
	}
	return errors.Join( //nolint:wrapcheck // operands are wrapped/annotated
		fmt.Errorf("verify %s after write %s: got %d (want 1..%d)", wsPath, wantStr, gotWS, maxUnmapLBA),
		rbErr,
	)
}

// boundLegacyRescanWriteSame clamps scsi_disk/<HCTL>/max_write_same_blocks to
// <= spec.maxUnmapLBA before a pre-6.11 SCSI rescan invokes
// sd_config_discard(SD_LBP_WS16), ensuring discard_max_bytes cannot exceed the
// target limit during rescan.  The returned finish callback disables
// provisioning_mode and restores max_write_same_blocks.
func boundLegacyRescanWriteSame(
	f sysfs, d lunDevice, spec shortVPDUnmapSpec,
) (finish func(rescanSucceeded bool) error, err error) {
	wsPath := f.scsiDeviceAttrPath(d.HCTL, "scsi_disk", d.HCTL, "max_write_same_blocks")
	origWS, err := readUint64Sysfs(wsPath)
	if err != nil {
		return nil, err
	}

	needRestore := origWS == 0 || origWS > uint64(spec.maxUnmapLBA)
	if needRestore {
		boundErr := applyWriteSameBound(f, wsPath, origWS, spec.maxUnmapLBA)
		if boundErr != nil {
			return nil, boundErr
		}
	}

	return func(rescanSucceeded bool) error {
		var errs []error
		if rescanSucceeded {
			disErr := disableProvisioningMode(f, spec.provModePath)
			if disErr != nil {
				errs = append(errs, disErr)
			}
		}
		if needRestore {
			restErr := restoreWriteSameBlocks(f, wsPath, origWS)
			if restErr != nil {
				errs = append(errs, restErr)
			}
		}
		return errors.Join(errs...)
	}, nil
}

// reconcileShortVPDUnmap enables SCSI UNMAP on a newly attached or rescanned
// iSCSI disk when the kernel left provisioning_mode disabled solely because the
// target sent a truncated [44, 64)-byte Block Limits VPD page (0xB0) despite
// advertising UNMAP in VPD page 0xB2.
func (i *Initiator) reconcileShortVPDUnmap(sid int, d lunDevice, devPath string, opts unmapReconcileOpts) error {
	spec, needed, err := readShortVPDUnmapSpec(i.fs, d)
	if err != nil || !needed {
		return err
	}
	if spec.alreadyUnmap {
		effectiveMaxBytes, clamped, limitErr := applyUnmapDiscardLimit(i.fs, d, spec)
		if limitErr != nil {
			return limitErr
		}
		if clamped {
			i.log.Info("clamped iSCSI UNMAP discard_max_bytes for target with truncated Block Limits VPD page",
				"sid", sid, "hctl", d.HCTL, "block", d.Block,
				"vpd_pgb0_len", spec.vpdLen, "max_unmap_lba", spec.maxUnmapLBA, "discard_max_bytes", effectiveMaxBytes)
		}
		return nil
	}
	return enableAndClampShortVPDUnmap(i, sid, d, devPath, spec, opts)
}
