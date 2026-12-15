package teamroster

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func benchmarkGroupLogFixture(b *testing.B, count int) (Store, string) {
	b.Helper()
	store := Store{Dir: b.TempDir()}
	group := "g-0011223344556677"
	path := filepath.Join(store.Dir, groupsDir, group, GroupLogFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		b.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	writer := bufio.NewWriterSize(file, 64<<10)
	encoder := json.NewEncoder(writer)
	for i := 1; i <= count; i++ {
		author := "a-1122334455667788"
		if i%4 == 0 {
			author = ByUser
		}
		line := GroupLine{
			Seq: int64(i), From: author, At: time.Unix(1740000000+int64(i), 0).UTC(),
			Kind: LinePost, Text: fmt.Sprintf("discussion row %06d with retained reading context and activity details", i),
		}
		if i%11 == 0 {
			line.Kind, line.Text, line.Event = LineEvent, "", EventWorking
		}
		if i%101 == 0 && line.Kind == LinePost {
			line.Source, line.RequestID = "scheduler", fmt.Sprintf("scheduled-%06d", i)
		}
		if err := encoder.Encode(line); err != nil {
			_ = file.Close()
			b.Fatal(err)
		}
	}
	if err := writer.Flush(); err != nil {
		_ = file.Close()
		b.Fatal(err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		b.Fatal(err)
	}
	if err := file.Close(); err != nil {
		b.Fatal(err)
	}
	if _, err := store.LinesBeforeThrough(group, 0, int64(count), 32); err != nil {
		b.Fatal(err)
	}
	return store, group
}

func BenchmarkGroupLogHistoryPage(b *testing.B) {
	for _, count := range []int{10000, 50000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			store, group := benchmarkGroupLogFixture(b, count)
			b.ResetTimer()
			for range b.N {
				page, err := store.LinesBeforeThrough(group, 0, int64(count), 32)
				if err != nil || len(page) != 32 {
					b.Fatal(err)
				}
				if _, err := store.PrefixDigest(group, int64(count)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkGroupLogUnread(b *testing.B) {
	store, group := benchmarkGroupLogFixture(b, 50000)
	digest, err := store.PrefixDigest(group, 25000)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("initial", func(b *testing.B) {
		for range b.N {
			stats, err := store.GroupReadStats(group, 0, "")
			if err != nil || stats.Unread == 0 {
				b.Fatal(err)
			}
		}
	})
	b.Run("watermark", func(b *testing.B) {
		for range b.N {
			stats, err := store.GroupReadStats(group, 25000, digest)
			if err != nil || !stats.Valid {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkGroupLogAppend(b *testing.B) {
	store, group := benchmarkGroupLogFixture(b, 50000)
	b.ResetTimer()
	for i := range b.N {
		if _, err := store.AppendLine(context.Background(), group, GroupLine{
			From: ByUser, Kind: LinePost, Text: fmt.Sprintf("append %d", i),
		}); err != nil {
			b.Fatal(err)
		}
	}
}
