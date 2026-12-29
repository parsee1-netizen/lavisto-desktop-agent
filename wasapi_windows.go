//go:build windows

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procCoCreateInstance = modOle32.NewProc("CoCreateInstance")
	procCoTaskMemFree    = modOle32.NewProc("CoTaskMemFree")
	procCoUninitialize   = modOle32.NewProc("CoUninitialize")
)

var (
	clsidMMDeviceEnumerator = windows.GUID{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator  = windows.GUID{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioClient         = windows.GUID{Data1: 0x1CB9AD4C, Data2: 0xDBFA, Data3: 0x4C32, Data4: [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidIAudioCaptureClient  = windows.GUID{Data1: 0xC8ADBD64, Data2: 0xE71E, Data3: 0x48A0, Data4: [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
)

type waveFormatEx struct {
	wFormatTag      uint16
	nChannels       uint16
	nSamplesPerSec  uint32
	nAvgBytesPerSec uint32
	nBlockAlign     uint16
	wBitsPerSample  uint16
	cbSize          uint16
}

type waveFormatExtensible struct {
	Format        waveFormatEx
	Samples       uint16
	dwChannelMask uint32
	SubFormat     windows.GUID
}

func comVTable(obj uintptr) *[32]uintptr {
	vptr := *(*uintptr)(osPtr(obj))
	return (*[32]uintptr)(osPtr(vptr))
}

func comRelease(obj uintptr) {
	if obj == 0 {
		return
	}
	vt := comVTable(obj)
	syscall.SyscallN(vt[2], obj)
}

// StreamSystemAudioLoopback captures live Windows speaker output via native WASAPI Loopback
// and streams 16 kHz 16-bit mono little-endian PCM to w until ctx is canceled.
func (h *WindowsHost) StreamSystemAudioLoopback(ctx context.Context, w io.Writer, flush func()) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const coinitMultithreaded = 0x0
	hrInit, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	if hrInit == 0 || hrInit == 1 {
		defer procCoUninitialize.Call()
	}

	const clsctxAll = 0x17
	var pEnum uintptr
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
		0,
		clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
		uintptr(unsafe.Pointer(&pEnum)),
	)
	if hr != 0 || pEnum == 0 {
		return errors.New("WASAPI MMDeviceEnumerator unavailable")
	}
	defer comRelease(pEnum)

	// IMMDeviceEnumerator::GetDefaultAudioEndpoint(eRender=0, eConsole=0, &pDevice)
	var pDevice uintptr
	hr, _, _ = syscall.SyscallN(comVTable(pEnum)[4], pEnum, 0, 0, uintptr(unsafe.Pointer(&pDevice)))
	if hr != 0 || pDevice == 0 {
		return errors.New("no default Windows speaker output device found")
	}
	defer comRelease(pDevice)

	// IMMDevice::Activate(IID_IAudioClient, CLSCTX_ALL, nil, &pAudioClient)
	var pAudioClient uintptr
	hr, _, _ = syscall.SyscallN(
		comVTable(pDevice)[3],
		pDevice,
		uintptr(unsafe.Pointer(&iidIAudioClient)),
		clsctxAll,
		0,
		uintptr(unsafe.Pointer(&pAudioClient)),
	)
	if hr != 0 || pAudioClient == 0 {
		return errors.New("could not activate WASAPI IAudioClient")
	}
	defer comRelease(pAudioClient)

	// IAudioClient::GetMixFormat(&pFmt)
	var pFmt uintptr
	hr, _, _ = syscall.SyscallN(comVTable(pAudioClient)[8], pAudioClient, uintptr(unsafe.Pointer(&pFmt)))
	if hr != 0 || pFmt == 0 {
		return errors.New("WASAPI GetMixFormat failed")
	}
	defer procCoTaskMemFree.Call(pFmt)

	fmtEx := (*waveFormatEx)(osPtr(pFmt))
	channels := int(fmtEx.nChannels)
	sampleRate := int(fmtEx.nSamplesPerSec)
	bitsPerSample := int(fmtEx.wBitsPerSample)
	if channels < 1 || sampleRate < 8000 {
		return errors.New("invalid WASAPI mix format")
	}

	isFloat := fmtEx.wFormatTag == 3
	if fmtEx.wFormatTag == 0xFFFE && fmtEx.cbSize >= 22 {
		ext := (*waveFormatExtensible)(osPtr(pFmt))
		if ext.SubFormat.Data1 == 0x00000003 {
			isFloat = true
		}
	}

	// IAudioClient::Initialize(SHARED=0, LOOPBACK=0x00020000, 100ms = 1_000_000 hns, 0, pFmt, nil)
	const audclntStreamFlagsLoopback = 0x00020000
	const bufferDuration100ns = 1000000
	hr, _, _ = syscall.SyscallN(
		comVTable(pAudioClient)[3],
		pAudioClient,
		0,
		audclntStreamFlagsLoopback,
		bufferDuration100ns,
		0,
		pFmt,
		0,
	)
	if hr != 0 {
		return errors.New("WASAPI loopback Initialize failed")
	}

	// IAudioClient::GetService(IID_IAudioCaptureClient, &pCapture)
	var pCapture uintptr
	hr, _, _ = syscall.SyscallN(
		comVTable(pAudioClient)[14],
		pAudioClient,
		uintptr(unsafe.Pointer(&iidIAudioCaptureClient)),
		uintptr(unsafe.Pointer(&pCapture)),
	)
	if hr != 0 || pCapture == 0 {
		return errors.New("WASAPI IAudioCaptureClient unavailable")
	}
	defer comRelease(pCapture)

	// IAudioClient::Start()
	hr, _, _ = syscall.SyscallN(comVTable(pAudioClient)[10], pAudioClient)
	if hr != 0 {
		return errors.New("WASAPI loopback Start failed")
	}
	defer syscall.SyscallN(comVTable(pAudioClient)[11], pAudioClient) // Stop()

	const targetRate = 16000.0
	step := float64(sampleRate) / targetRate
	phase := 0.0
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	var outBuf []byte
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			for {
				var packetFrames uint32
				hr, _, _ = syscall.SyscallN(comVTable(pCapture)[5], pCapture, uintptr(unsafe.Pointer(&packetFrames)))
				if hr != 0 || packetFrames == 0 {
					break
				}
				var pData uintptr
				var numFrames uint32
				var flags uint32
				hr, _, _ = syscall.SyscallN(
					comVTable(pCapture)[3],
					pCapture,
					uintptr(unsafe.Pointer(&pData)),
					uintptr(unsafe.Pointer(&numFrames)),
					uintptr(unsafe.Pointer(&flags)),
					0,
					0,
				)
				if hr != 0 {
					break
				}

				const audclntBufferFlagsSilent = 0x2
				nFrames := int(numFrames)
				if nFrames > 0 {
					mono := make([]float32, nFrames)
					if (flags&audclntBufferFlagsSilent) == 0 && pData != 0 {
						if isFloat && bitsPerSample == 32 {
							rawF := unsafe.Slice((*float32)(osPtr(pData)), nFrames*channels)
							for i := 0; i < nFrames; i++ {
								var acc float32
								base := i * channels
								for ch := 0; ch < channels; ch++ {
									acc += rawF[base+ch]
								}
								mono[i] = acc / float32(channels)
							}
						} else if bitsPerSample == 16 {
							rawI := unsafe.Slice((*int16)(osPtr(pData)), nFrames*channels)
							for i := 0; i < nFrames; i++ {
								var acc float32
								base := i * channels
								for ch := 0; ch < channels; ch++ {
									acc += float32(rawI[base+ch]) / 32768.0
								}
								mono[i] = acc / float32(channels)
							}
						}
					}

					outBuf = outBuf[:0]
					for phase < float64(nFrames) {
						idx := int(phase)
						s := mono[idx]
						if s > 1 {
							s = 1
						} else if s < -1 {
							s = -1
						}
						v := int16(math.Round(float64(s) * 32767.0))
						var b2 [2]byte
						binary.LittleEndian.PutUint16(b2[:], uint16(v))
						outBuf = append(outBuf, b2[0], b2[1])
						phase += step
					}
					phase -= float64(nFrames)
				}

				// IAudioCaptureClient::ReleaseBuffer(numFrames)
				syscall.SyscallN(comVTable(pCapture)[4], pCapture, uintptr(numFrames))

				if len(outBuf) > 0 {
					if _, err := w.Write(outBuf); err != nil {
						return nil
					}
					if flush != nil {
						flush()
					}
				}
			}
		}
	}
}
