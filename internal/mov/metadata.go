package mov

import (
	"encoding/binary"
	"math"
)

// Metadata is a value a movie says about itself, such as its camera's name.
type Metadata struct {
	Key   string // reverse-DNS, such as "com.apple.proapps.modelname"
	kind  int
	value []byte
}

// Types of metadata values (QuickTime File Format, "Well-known types").
const (
	metadataUTF8    = 1
	metadataFloat32 = 23
)

// TextMetadata is a value that is text.
func TextMetadata(key, text string) Metadata {
	return Metadata{Key: key, kind: metadataUTF8, value: []byte(text)}
}

// NumberMetadata is a value that is a 32-bit float.
func NumberMetadata(key string, number float64) Metadata {
	return Metadata{Key: key, kind: metadataFloat32, value: binary.BigEndian.AppendUint32(nil, math.Float32bits(float32(number)))}
}

// metadataAtom lists the keys and then the values, which refer to them by
// number, from 1.
func metadataAtom(items []Metadata) *atom {
	const namespace, anyLocale = "mdta", 0
	keys, values := u32(0, len(items)), []byte(nil)
	for i, item := range items {
		keys = leaf(namespace, []byte(item.Key)).appendTo(keys)
		data := leaf("data", u32(item.kind, anyLocale), item.value)
		values = leaf(string(u32(i+1)), data.appendTo(nil)).appendTo(values)
	}
	return &atom{kind: "meta", children: []*atom{
		handlerAtom("\x00\x00\x00\x00", namespace), leaf("keys", keys), leaf("ilst", values),
	}}
}
