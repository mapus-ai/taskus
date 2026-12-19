package quality

import (
	"strings"
	"testing"
)

func TestRenderIsStrict(t *testing.T) {
	md := "# Сводка качества за [2026-12-04, 2026-12-18)\n\n" +
		BlockBegin + "\nтекст\n" + BlockEnd + "\n\n" +
		"| a | b |\n|---|--:|\n| 1 | 2 |\n\n" +
		"[карта](https://mapus.ai/map/abc) [внутр](../quality_index.md) [js](javascript:alert(1)) [http](http://x.example)\n\n" +
		"<script>alert(1)</script><img src=https://x.example/a.png onerror=alert(1)>\n\n" +
		"![картинка](https://x.example/b.png) <span style=\"color:red\">красный</span>\n"
	html, title, err := Render(md)
	if err != nil {
		t.Fatal(err)
	}
	if title != "Сводка качества за [2026-12-04, 2026-12-18)" {
		t.Fatalf("title %q", title)
	}
	for _, bad := range []string{"<script", "alert(1)</script", "<img", "onerror", "javascript:", "http://x.example",
		"../quality_index.md", "style=", "<span", "quality_index:begin"} {
		if strings.Contains(html, bad) {
			t.Errorf("%q is in the page:\n%s", bad, html)
		}
	}
	for _, good := range []string{`<a href="https://mapus.ai/map/abc" rel="nofollow noreferrer noopener" target="_blank">карта</a>`,
		"<table>", `<td align="right">2</td>`, "внутр"} {
		if !strings.Contains(html, good) {
			t.Errorf("%q is missing:\n%s", good, html)
		}
	}
}
