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
)

const (
	vpdPageBlockLimits         = 0xb0
	vpdPageBlockProvisioning   = 0xb2
	vpdBlockLimitsMinShortLen  = 44
	vpdBlockLimitsFullLen      = 64
	vpdBlockProvisioningMinLen = 8
	vpdBlockProvisioningTPUBit = 0x80

	provisioningModeDisabled = "disabled"
	provisioningModeUnmap    = "unmap"
	minLogicalBlockSize      = 512
)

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

// computeAlignedDiscardMaxBytes clamps the target's UNMAP LBA limit against
// currentMaxBytes and rounds down to a multiple of max(granularity, 512),
// matching blk-sysfs queue_max_discard_sectors_store() requirements.
func computeAlignedDiscardMaxBytes(maxUnmapLBA uint32, logicalBlockSize, currentMaxBytes, granularity uint64) uint64 {
	if logicalBlockSize == 0 {
		return 0
	}
	targetMaxBytes := uint64(math.MaxUint64)
	if uint64(maxUnmapLBA) <= math.MaxUint64/logicalBlockSize {
		targetMaxBytes = uint64(maxUnmapLBA) * logicalBlockSize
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

func rollbackProvisioningDisabled(provModePath string, cause error) error {
	rbErr := writeSysfsAttr(provModePath, provisioningModeDisabled)
	if rbErr != nil {
		return fmt.Errorf("%w (rollback %s to %q: %w)", cause, provModePath, provisioningModeDisabled, rbErr)
	}
	return cause
}

type shortVPDUnmapSpec struct {
	provModePath     string
	vpdLen           int
	maxUnmapLBA      uint32
	logicalBlockSize uint64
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
	if mode != provisioningModeDisabled {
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
	}, true, nil
}

func enableUnmapProvisioning(provModePath string) error {
	err := writeSysfsAttr(provModePath, provisioningModeUnmap)
	if err != nil {
		return err
	}
	gotMode, err := readTrimmed(provModePath)
	if err != nil {
		return fmt.Errorf("verify %s after write %q: %w", provModePath, provisioningModeUnmap, err)
	}
	if gotMode != provisioningModeUnmap {
		return fmt.Errorf("verify %s after write %q: got %q", provModePath, provisioningModeUnmap, gotMode)
	}
	return nil
}

func applyUnmapDiscardLimit(f sysfs, d lunDevice, spec shortVPDUnmapSpec) (uint64, error) {
	discardMaxPath := f.scsiDeviceAttrPath(d.HCTL, "block", d.Block, "queue", "discard_max_bytes")
	currentMaxBytes, err := readUint64Sysfs(discardMaxPath)
	if err != nil {
		return 0, rollbackProvisioningDisabled(spec.provModePath, err)
	}
	if currentMaxBytes == 0 {
		return 0, rollbackProvisioningDisabled(
			spec.provModePath,
			fmt.Errorf("verify %s after enabling unmap on %s (%s): got 0", discardMaxPath, d.Block, d.HCTL),
		)
	}

	granularityPath := f.scsiDeviceAttrPath(d.HCTL, "block", d.Block, "queue", "discard_granularity")
	granularity, err := readUint64Sysfs(granularityPath)
	if err != nil {
		return 0, rollbackProvisioningDisabled(spec.provModePath, err)
	}

	want := computeAlignedDiscardMaxBytes(spec.maxUnmapLBA, spec.logicalBlockSize, currentMaxBytes, granularity)
	if want == 0 {
		return 0, rollbackProvisioningDisabled(
			spec.provModePath,
			fmt.Errorf("computed aligned discard_max_bytes is 0 for %s (%s): max_unmap_lba=%d lbs=%d current=%d granularity=%d",
				d.Block, d.HCTL, spec.maxUnmapLBA, spec.logicalBlockSize, currentMaxBytes, granularity),
		)
	}
	if want >= currentMaxBytes {
		return currentMaxBytes, nil
	}

	wantStr := strconv.FormatUint(want, 10)
	err = writeSysfsAttr(discardMaxPath, wantStr)
	if err != nil {
		return 0, rollbackProvisioningDisabled(spec.provModePath, err)
	}
	gotMaxBytes, err := readUint64Sysfs(discardMaxPath)
	if err != nil {
		return 0, rollbackProvisioningDisabled(
			spec.provModePath,
			fmt.Errorf("verify %s after write %s: %w", discardMaxPath, wantStr, err),
		)
	}
	if gotMaxBytes == 0 || gotMaxBytes > want {
		return 0, rollbackProvisioningDisabled(
			spec.provModePath,
			fmt.Errorf("verify %s after write %s: got %d", discardMaxPath, wantStr, gotMaxBytes),
		)
	}
	return gotMaxBytes, nil
}

// reconcileShortVPDUnmap enables SCSI UNMAP on a newly attached or rescanned
// iSCSI disk when the kernel left provisioning_mode disabled solely because the
// target sent a truncated [44, 64)-byte Block Limits VPD page (0xB0) despite
// advertising UNMAP in VPD page 0xB2.
func (i *Initiator) reconcileShortVPDUnmap(sid int, d lunDevice) error {
	spec, needed, err := readShortVPDUnmapSpec(i.fs, d)
	if err != nil || !needed {
		return err
	}
	err = enableUnmapProvisioning(spec.provModePath)
	if err != nil {
		return err
	}
	effectiveMaxBytes, err := applyUnmapDiscardLimit(i.fs, d, spec)
	if err != nil {
		return err
	}
	i.log.Info("enabled iSCSI UNMAP for target with truncated Block Limits VPD page",
		"sid", sid, "hctl", d.HCTL, "block", d.Block,
		"vpd_pgb0_len", spec.vpdLen, "max_unmap_lba", spec.maxUnmapLBA, "discard_max_bytes", effectiveMaxBytes)
	return nil
}
