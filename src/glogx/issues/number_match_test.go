package issues

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// shell の issue_find_by_number (scripts/lib/issue_numbers.sh) も同じ表を tests/issues/test_issue_find_by_number.sh で読む。
func TestHasNumberMatchesSharedTable(t *testing.T) {
	f, err := os.Open("testdata/number_match.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) != 3 {
			t.Fatalf("列が 3 つでない行: %q", line)
		}
		rows++
		name, num, want := cols[0], cols[1], cols[2] == "1"
		if got := HasNumber(newIssue("/r/issues/done", name), num); got != want {
			t.Errorf("HasNumber(%s, %s) = %v, want %v", name, num, got, want)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if rows == 0 {
		t.Fatal("表から 1 行も読めない")
	}
}
