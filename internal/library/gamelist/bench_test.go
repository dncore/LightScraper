package gamelist

import (
	"fmt"
	"strings"
	"testing"
)

func syntheticGamelist(entries int) []byte {
	var builder strings.Builder
	builder.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<gameList>\n")
	for i := 0; i < entries; i++ {
		fmt.Fprintf(&builder, `  <game id="%d">
    <path>./Game %04d (USA).nes</path>
    <name>Game %04d</name>
    <desc>A synthetic benchmark description for entry %d.</desc>
    <image>./images/Game%04d-image.png</image>
    <rating>0.8</rating>
    <releasedate>19900101T000000</releasedate>
  </game>
`, i, i, i, i, i)
	}
	builder.WriteString("</gameList>\n")
	return []byte(builder.String())
}

func BenchmarkParseGamelist(b *testing.B) {
	data := syntheticGamelist(200)
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for i := 0; i < b.N; i++ {
		if _, err := Parse("/roms/nes", data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseEditMarshal(b *testing.B) {
	data := syntheticGamelist(200)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		doc, err := Parse("/roms/nes", data)
		if err != nil {
			b.Fatal(err)
		}
		if err := doc.SetField(10, "name", 0, "Updated Name"); err != nil {
			b.Fatal(err)
		}
		if _, err := doc.Marshal(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGamelistDataset(b *testing.B) {
	for _, entries := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprintf("parse_%d", entries), func(b *testing.B) {
			data := syntheticGamelist(entries)
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				doc, err := Parse("/roms/nes", data)
				if err != nil {
					b.Fatal(err)
				}
				if doc.EntryCount() != entries {
					b.Fatalf("parsed %d entries, want %d", doc.EntryCount(), entries)
				}
			}
		})
	}
}
