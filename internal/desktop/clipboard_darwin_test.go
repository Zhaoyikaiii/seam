// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"errors"
	"image/color"
	"testing"

	"github.com/ebitengine/purego/objc"
)

// Only exercise a private pasteboard; never change a developer's clipboard.
func TestPrivatePasteboard(t *testing.T) {
	if err := withPasteboard(func(_ objc.ID) error {
		sel := objc.RegisterName
		pb := objc.ID(objc.GetClass("NSPasteboard")).Send(sel("pasteboardWithUniqueName"))
		if pb == 0 {
			t.Fatal("private pasteboard unavailable")
		}
		defer pb.Send(sel("releaseGlobally"))
		old := pbVersion(pb)
		c := ClipboardContent{Text: "Seam 中文 🖼\n第二行"}
		v, err := writePasteboard(pb, c, &old)
		if err != nil || v == old || v != pbVersion(pb) {
			t.Fatalf("text write: version %d, %v", v, err)
		}
		if got, err := readPasteboard(pb, true); err != nil || got.Text != c.Text {
			t.Fatalf("text read: %v", err)
		}
		img := clipboardSample(t)
		if _, err := writePasteboard(pb, img, &old); !errors.Is(err, ErrClipboardChanged) {
			t.Fatal("stale write accepted")
		}
		if _, err := writePasteboard(pb, img, &v); err != nil {
			return err
		}
		for _, format := range []string{"public.png", "public.tiff"} {
			data := pb.Send(sel("dataForType:"), pbString(format))
			if data == 0 {
				t.Fatalf("missing %s", format)
			}
			pb.Send(sel("clearContents"))
			pb.Send(sel("setData:forType:"), data, pbString(format))
			got, err := readPasteboard(pb, true)
			if err != nil {
				t.Fatalf("read %s: %v", format, err)
			}
			decoded, err := got.decodeImage()
			if err != nil {
				return err
			}
			if decoded.Bounds().Dx() != 3 || decoded.Bounds().Dy() != 2 ||
				color.NRGBAModel.Convert(decoded.At(0, 0)) != (color.NRGBA{255, 0, 0, 255}) ||
				color.NRGBAModel.Convert(decoded.At(2, 1)).(color.NRGBA).A != 128 {
				t.Errorf("corrupt %s pixels", format)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
