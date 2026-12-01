//go:build windows

package main

import (
	"errors"
	"fmt"
	"sort"
	"syscall"
	"unsafe"
)

var (
	winspool          = syscall.NewLazyDLL("winspool.drv")
	procEnumPrinters  = winspool.NewProc("EnumPrintersW")
	procOpenPrinter   = winspool.NewProc("OpenPrinterW")
	procClosePrinter  = winspool.NewProc("ClosePrinter")
	procStartDocPrint = winspool.NewProc("StartDocPrinterW")
	procEndDocPrinter = winspool.NewProc("EndDocPrinter")
	procStartPage     = winspool.NewProc("StartPagePrinter")
	procEndPage       = winspool.NewProc("EndPagePrinter")
	procWritePrinter  = winspool.NewProc("WritePrinter")
)

const (
	printerEnumLocal       = 0x2
	printerEnumConnections = 0x4
)

// PRINTER_INFO_4W: name, server, attributes
type printerInfo4 struct {
	PrinterName *uint16
	ServerName  *uint16
	Attributes  uint32
}

func listPrinters() ([]string, error) {
	flags := uintptr(printerEnumLocal | printerEnumConnections)
	var needed, returned uint32
	// the first call only tells how big the buffer must be
	procEnumPrinters.Call(flags, 0, 4, 0, 0, uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if needed == 0 {
		return []string{}, nil
	}
	buf := make([]byte, needed)
	r, _, err := procEnumPrinters.Call(flags, 0, 4, uintptr(unsafe.Pointer(&buf[0])), uintptr(needed),
		uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if r == 0 {
		return nil, fmt.Errorf("could not list printers: %v", err)
	}
	out := make([]string, 0, returned)
	size := unsafe.Sizeof(printerInfo4{})
	for i := uint32(0); i < returned; i++ {
		p := (*printerInfo4)(unsafe.Pointer(&buf[uintptr(i)*size]))
		out = append(out, utf16Ptr(p.PrinterName))
	}
	sort.Strings(out)
	return out, nil
}

// utf16Ptr reads a NUL-terminated UTF-16 string that lives inside the enum buffer.
func utf16Ptr(p *uint16) string {
	if p == nil {
		return ""
	}
	var s []uint16
	for ptr := unsafe.Pointer(p); ; ptr = unsafe.Add(ptr, 2) {
		c := *(*uint16)(ptr)
		if c == 0 {
			break
		}
		s = append(s, c)
	}
	return syscall.UTF16ToString(s)
}

type docInfo1 struct {
	DocName    *uint16
	OutputFile *uint16
	Datatype   *uint16
}

// printSpooler sends raw bytes (ESC/POS) to an installed Windows printer, bypassing the driver.
func printSpooler(name string, data []byte) error {
	pn, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return errors.New("printer name is not valid")
	}
	var h syscall.Handle
	if r, _, e := procOpenPrinter.Call(uintptr(unsafe.Pointer(pn)), uintptr(unsafe.Pointer(&h)), 0); r == 0 {
		return fmt.Errorf("cannot open printer %q (is the name right and the printer on?): %v", name, e)
	}
	defer procClosePrinter.Call(uintptr(h))

	doc, _ := syscall.UTF16PtrFromString("POS receipt")
	raw, _ := syscall.UTF16PtrFromString("RAW")
	di := docInfo1{DocName: doc, Datatype: raw}
	if r, _, e := procStartDocPrint.Call(uintptr(h), 1, uintptr(unsafe.Pointer(&di))); r == 0 {
		return fmt.Errorf("printer refused the job: %v", e)
	}
	defer procEndDocPrinter.Call(uintptr(h))
	if r, _, e := procStartPage.Call(uintptr(h)); r == 0 {
		return fmt.Errorf("printer refused the page: %v", e)
	}
	defer procEndPage.Call(uintptr(h))

	var written uint32
	if len(data) > 0 {
		if r, _, e := procWritePrinter.Call(uintptr(h), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&written))); r == 0 {
			return fmt.Errorf("could not send data to the printer: %v", e)
		}
		if int(written) != len(data) {
			return errors.New("printer took only part of the data")
		}
	}
	return nil
}
