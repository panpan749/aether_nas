package main

import (
	"bytes"
	"encoding/hex"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestExifPhotoOrientation(t *testing.T) {
	if imageMagickPath() == "" {
		t.Skip("requires ImageMagick")
	}
	f := startFixture(t, t.TempDir())
	defer f.close()
	var pixelData bytes.Buffer
	if err := jpeg.Encode(&pixelData, image.NewRGBA(image.Rect(0, 0, 12, 6)), nil); err != nil {
		t.Fatal(err)
	}
	// JPEG APP1 with one little-endian TIFF tag, Orientation = 6 (rotate 90 degrees clockwise).
	app1, err := hex.DecodeString("ffe1002245786966000049492a0008000000010012010300010000000600000000000000")
	if err != nil {
		t.Fatal(err)
	}
	source := bytes.Join([][]byte{pixelData.Bytes()[:2], app1, pixelData.Bytes()[2:]}, nil)
	if err := os.WriteFile(filepath.Join(f.a.data, "portrait.jpg"), source, 0600); err != nil {
		t.Fatal(err)
	}
	f.scan()
	s, out := f.call("GET", "files/"+fid("data", "portrait.jpg")+"/thumbnail", nil, nil, true)
	if s != 200 {
		t.Fatal(s, string(out))
	}
	size, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil || size.Width != 6 || size.Height != 12 {
		t.Fatalf("oriented thumbnail %dx%d: %v", size.Width, size.Height, err)
	}
}

func TestActualMediaPreviews(t *testing.T) {
	f := startFixture(t, t.TempDir())
	defer f.close()
	for _, name := range []string{"forest-lake.jpg", "lake-film.mp4"} {
		data, e := os.ReadFile(filepath.Join("..", "web", "public", "media", name))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(f.a.data, name), data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	f.scan()
	for _, name := range []string{"forest-lake.jpg", "lake-film.mp4"} {
		id := fid("data", name)
		s, body := f.call("GET", "files/"+id+"/preview", nil, map[string]string{"Range": "bytes=0-1023"}, true)
		if s != 206 || len(body) != 1024 {
			t.Fatal(name, s, len(body))
		}
		if name == "lake-film.mp4" {
			if _, e := exec.LookPath("ffmpeg"); e != nil {
				continue
			}
		}
		s, body = f.call("GET", "files/"+id+"/thumbnail", nil, nil, true)
		if s != 200 {
			t.Fatal(name, s, string(body))
		}
		if _, e := jpeg.DecodeConfig(bytes.NewReader(body)); e != nil {
			t.Fatal(name, e)
		}
	}
}
