package app

import (
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetCaptureBoundedReadsAndOrderedPublish(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	t.Chdir(t.TempDir())
	const prefix = "https://github.com/acme/widget/pull/"
	logDir := t.TempDir()
	t.Setenv("JOBS", logDir)
	writeMockGH(t, `#!/bin/sh
set -eu
n=${3##*/}
case "$2" in
 view)
   echo "$n" >> "$JOBS/views"
   touch "$JOBS/$n"
   if [ "$n" = 1 ]; then
      i=0
      until [ -f "$JOBS/2" ] && [ -f "$JOBS/3" ]; do
         i=$((i+1))
         [ "$i" -lt 200 ] || exit 1
         sleep 0.01
      done
      test ! -f "$JOBS/4" || exit 1
   fi
   if [ "$n" = 6 ]; then echo "error connecting to github.com" >&2; exit 1; fi
   printf '{"number":%s,"baseRefOid":"aaaa","headRefOid":"bbbb","url":"https://github.com/acme/widget/pull/%s","state":"OPEN","title":"PR %s"}' "$n" "$n" "$n";;
 diff)
   printf 'diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-old\n+new\n';;
esac
`)
	refs := []string{prefix + "1", prefix + "3", prefix + "2", prefix + "3/files", prefix + "4"}
	reviews, err := captureSet(store, "", refs)
	require.NoError(t, err)
	require.Equal(t, []string{prReviewID(refs[0]), prReviewID(refs[1]), prReviewID(refs[2]), prReviewID(refs[4])}, reviewIDs(reviews))
	data, err := os.ReadFile(filepath.Join(logDir, "views"))
	require.NoError(t, err)
	// With no checkout each PR is checked twice, once on each side of gh pr diff.
	require.Equal(t, 2, strings.Count(string(data), "3\n"))
	failed, err := captureSet(store, "", []string{prefix + "5", prefix + "6", prefix + "7", prefix + "8"})
	require.ErrorContains(t, err, prefix+"6")
	require.Nil(t, failed)
	_, err = store.Read(prReviewID(prefix + "5"))
	require.NoError(t, err)
	for _, n := range []string{"6", "7", "8"} {
		_, err := store.Read(prReviewID(prefix + n))
		require.ErrorIs(t, err, os.ErrNotExist)
	}
	require.NoFileExists(t, filepath.Join(logDir, "8"))
}
