package catalogue

import "testing"

func TestReadLink(t *testing.T) {
	for link, want := range map[string][2]string{
		"https://music.youtube.com/playlist?list=PLFgquLnL59alCl_2TQvOiD5Vgm1hCaGSI&si=x":  {"PLFgquLnL59alCl_2TQvOiD5Vgm1hCaGSI", ""},
		" https://www.youtube.com/watch?v=abcdefghijk&list=PLFgquLnL59alCl_2TQvOiD5Vgm1h ": {"PLFgquLnL59alCl_2TQvOiD5Vgm1h", ""},
		"https://music.youtube.com/browse/MPREb_X7QffEAYTTO":                               {"", "MPREb_X7QffEAYTTO"},
	} {
		playlistID, albumID, err := readLink(link)
		if err != nil || playlistID != want[0] || albumID != want[1] {
			t.Errorf("%s: got %q, %q, %v", link, playlistID, albumID, err)
		}
	}
	for _, link := range []string{
		"", "music", "https://music.youtube.com/", "https://www.youtube.com/watch?v=abcdefghijk",
		"https://example.com/playlist?list=PLFgquLnL59alCl_2TQvOiD5Vgm1h", "file:///playlist?list=PLFgquLnL59alCl_2TQvOiD5Vgm1h",
	} {
		if _, _, err := readLink(link); err == nil {
			t.Errorf("%q was accepted", link)
		}
	}
}
