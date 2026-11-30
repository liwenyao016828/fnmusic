package search

import "testing"

func TestNetEaseSearchVersionCredits(t *testing.T) {
	useStubClient(t, stubRT{status: 200, body: `{"result":{"songs":[
		{"id":1,"name":"Song","ar":[{"name":"Original Artist"}],"originCoverType":1},
		{"id":2,"name":"Song","ar":[{"name":"Other Singer"}],"originCoverType":2,"originSongSimpleData":{"artists":[{"name":"Original Artist"}]}},
		{"id":3,"name":"Song","ar":[{"name":"Original Artist"}],"originCoverType":0},
		{"id":4,"name":"Song","ar":[{"name":"Remix Artist"}],"originCoverType":3}
	]}}`})
	got := searchNetEaseRaw("Song", 1, 4)
	if len(got) != 4 {
		t.Fatalf("got %d songs, want 4", len(got))
	}
	wantTypes := []string{"original", "cover", "", ""}
	wantArtists := []string{"Original Artist", "Original Artist", "", ""}
	for i, song := range got {
		if song.VersionType != wantTypes[i] || song.OriginalArtist != wantArtists[i] {
			t.Errorf("song %d: type %q, original artist %q; want %q, %q", i, song.VersionType, song.OriginalArtist, wantTypes[i], wantArtists[i])
		}
	}
}
