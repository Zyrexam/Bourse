




package journal

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Record: 8-byte header, length + CRC-32C little-endian, then one encoded Entry.
const (
	header    = 8
	maxRecord = 1 << 16 // so a damaged length can't request gigabytes
)


var castagnoli = crc32.MakeTable(crc32.Castagnoli)

var (
	ErrTorn    = errors.New("the journal ends in the middle of a record")
	ErrCorrupt = errors.New("a record in the journal is damaged")
)


type Writer struct {
	f       *os.File
	buf     []byte 
	scratch []byte 
}


func Create(path string) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	
	// a new file is durable only once its directory entry is on disk
	if err := syncDir(filepath.Dir(path)); err != nil {
		f.Close()
		return nil, err
	}
	return &Writer{f: f}, nil
}


func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}


func (w *Writer) Append(e *Entry) error {
	payload, _ := e.AppendBinary(w.scratch[:0])
	if len(payload) > maxRecord {
		return fmt.Errorf("an entry of %d bytes is too big for the journal", len(payload))
	}
	w.scratch = payload
	w.buf = binary.LittleEndian.AppendUint32(w.buf, uint32(len(payload)))
	w.buf = binary.LittleEndian.AppendUint32(w.buf, crc32.Checksum(payload, castagnoli))
	w.buf = append(w.buf, payload...)
	return nil
}


// durable only after Sync
func (w *Writer) Sync() error {
	if _, err := w.f.Write(w.buf); err != nil {
		return err
	}
	w.buf = w.buf[:0]
	return w.f.Sync()
}


// entries appended since last Sync are lost
func (w *Writer) Close() error {
	return w.f.Close()
}


type Reader struct {
	r   *bufio.Reader
	off int64 
}


func NewReader(r io.Reader) *Reader {
	return &Reader{r: bufio.NewReader(r)}
}



func (r *Reader) Next() (Entry, error) {
	var h [header]byte
	if _, err := io.ReadFull(r.r, h[:]); err == io.EOF {
		return Entry{}, io.EOF
	} else if err != nil {
		return Entry{}, r.damaged(err)
	}
	size, sum := binary.LittleEndian.Uint32(h[:4]), binary.LittleEndian.Uint32(h[4:])
	if size == 0 || size > maxRecord {
		return Entry{}, r.damaged(ErrCorrupt)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r.r, payload); err != nil {
		return Entry{}, r.damaged(err)
	}
	if crc32.Checksum(payload, castagnoli) != sum {
		return Entry{}, r.damaged(ErrCorrupt)
	}
	var e Entry
	if err := e.UnmarshalBinary(payload); err != nil {
		return Entry{}, r.damaged(ErrCorrupt)
	}
	r.off += header + int64(size)
	return e, nil
}


func (r *Reader) damaged(err error) error {
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		err = ErrTorn
	}
	return fmt.Errorf("%w, at offset %d", err, r.off)
}


func (r *Reader) Offset() int64 {
	return r.off
}



func Open(path string, replay func(Entry) error) (*Writer, int64, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0)
	if errors.Is(err, fs.ErrNotExist) {
		w, err := Create(path)
		return w, 0, err
	}
	if err != nil {
		return nil, 0, err
	}
	cut, err := recoverFile(f, replay)
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return &Writer{f: f}, cut, nil
}


func recoverFile(f *os.File, replay func(Entry) error) (int64, error) {
	r := NewReader(f)
	for {
		e, err := r.Next()
		switch {
		case err == io.EOF:
			return 0, nil
		case errors.Is(err, ErrTorn):
			// torn tail is cut off; nobody was told it happened; next record starts clean
			info, err := f.Stat()
			if err != nil {
				return 0, err
			}
			if err := f.Truncate(r.Offset()); err != nil {
				return 0, err
			}
			return info.Size() - r.Offset(), f.Sync()
		case err != nil:
			return 0, err
		}
		if err := replay(e); err != nil {
			return 0, err
		}
	}
}
