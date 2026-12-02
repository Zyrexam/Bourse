package engine

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/fiston-user/bourse/internal/journal"
	"github.com/fiston-user/bourse/internal/market"
)


type snapshot struct {
	Input uint64 
	Books []bookState
}


type bookState struct {
	Symbol string
	Seq    uint64         
	ID     uint64         
	Orders []market.Order 
}


func (s *symbol) state() bookState {
	return bookState{Symbol: s.book.Instrument.Symbol, Seq: s.seq, ID: s.id, Orders: s.book.Orders()}
}



func (e *Engine) takeSnapshot() error {
	states := make(chan bookState, len(e.symbols))
	for _, s := range e.symbols {
		s.inbox <- command{state: states}
	}
	snap := snapshot{Input: e.input}
	for range e.symbols {
		snap.Books = append(snap.Books, <-states)
	}
	
	slices.SortFunc(snap.Books, func(a, b bookState) int { return cmp.Compare(a.Symbol, b.Symbol) })
	if err := writeSnapshot(filepath.Join(e.dir, snapshotFile), &snap); err != nil {
		return err
	}
	e.snapped = snap.Input
	return e.rotate()
}


func writeSnapshot(path string, snap *snapshot) error {
	b, err := encode(snap)
	if err != nil {
		return err
	}
	b = binary.LittleEndian.AppendUint32(b, crc32.Checksum(b, castagnoli))
	f, err := os.Create(path + ".tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}


var castagnoli = crc32.MakeTable(crc32.Castagnoli)


func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}



func (e *Engine) rotate() error {
	if err := e.journal.Close(); err != nil {
		return err
	}
	path := filepath.Join(e.dir, journalFile)
	if err := os.Rename(path, fmt.Sprintf("%s.%d", path, e.input)); err != nil {
		return err
	}
	j, err := journal.Create(path)
	if err != nil {
		return err
	}
	e.journal = j
	return nil
}


func (e *Engine) restore() error {
	snap, err := readSnapshot(filepath.Join(e.dir, snapshotFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil 
	}
	if err != nil {
		return err
	}
	for _, st := range snap.Books {
		s, ok := e.symbols[st.Symbol]
		if !ok {
			return fmt.Errorf("the snapshot has a book for %s, which this engine doesn't trade", st.Symbol)
		}
		s.seq, s.id = st.Seq, st.ID
		for _, o := range st.Orders {
			if err := s.book.Add(o); err != nil {
				return err
			}
		}
	}
	e.input, e.snapped, e.startup.Snapshot = snap.Input, snap.Input, snap.Input
	return nil
}


func encode(snap *snapshot) ([]byte, error) {
	var buf bytes.Buffer
	err := gob.NewEncoder(&buf).Encode(snap)
	return buf.Bytes(), err
}


func readSnapshot(path string) (*snapshot, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	n := len(b) - 4
	if n < 0 || crc32.Checksum(b[:n], castagnoli) != binary.LittleEndian.Uint32(b[n:]) {
		return nil, errors.New("the snapshot is damaged")
	}
	snap := &snapshot{}
	return snap, gob.NewDecoder(bytes.NewReader(b[:n])).Decode(snap)
}
