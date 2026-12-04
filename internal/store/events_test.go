package store_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/kkd16/parry/internal/store"
	"github.com/stretchr/testify/require"
)

func TestRecordEvent_RoundTrip(t *testing.T) {
	s := openTempStore(t)
	in := makeEvent(
		withRawName("Bash"),
		withBinary("rm"),
		withWorkdir("/proj/a"),
		withSession("sess-1"),
		withAction("observe"),
		withWouldAction("block"),
		withToolInput(map[string]any{"command": "rm -rf /"}),
	)

	before := time.Now().UTC().Truncate(time.Second)
	seedEvent(t, s, in)

	rows := listAll(t, s)
	require.Len(t, rows, 1)

	got := rows[0]
	require.Equal(t, in.ToolName, got.ToolName)
	require.Equal(t, in.RawName, got.RawName)
	require.Equal(t, in.Binary, got.Binary)
	require.Equal(t, in.Workdir, got.Workdir)
	require.Equal(t, in.Session, got.Session)
	require.Equal(t, in.Action, got.Action)
	require.Equal(t, in.WouldAction, got.WouldAction)
	require.Equal(t, in.Mode, got.Mode)
	if diff := cmp.Diff(in.ToolInput, got.ToolInput); diff != "" {
		t.Fatalf("ToolInput mismatch (-want +got):\n%s", diff)
	}

	ts, err := time.Parse(time.RFC3339, got.Timestamp)
	require.NoError(t, err)
	require.False(t, ts.Before(before), "timestamp %s before %s", ts, before)
	require.WithinDuration(t, time.Now().UTC(), ts, 2*time.Second)
}

func TestRecordEvent_NestedToolInput(t *testing.T) {
	s := openTempStore(t)
	in := makeEvent(
		withToolInput(map[string]any{
			"command": "ls",
			"opts":    map[string]any{"recursive": true, "depth": float64(3)},
		}),
	)
	seedEvent(t, s, in)

	rows := listAll(t, s)
	require.Len(t, rows, 1)
	if diff := cmp.Diff(in.ToolInput, rows[0].ToolInput); diff != "" {
		t.Fatalf("nested ToolInput mismatch (-want +got):\n%s", diff)
	}
}

func TestRecordEvent_PreservesEmptyFields(t *testing.T) {
	s := openTempStore(t)
	in := makeEvent(withMode("observe"), withSession("sess-x"))
	seedEvent(t, s, in)

	rows := listAll(t, s)
	require.Len(t, rows, 1)
	require.Equal(t, "", rows[0].RawName)
	require.Equal(t, "", rows[0].Binary)
	require.Equal(t, "", rows[0].File)
	require.Equal(t, "", rows[0].Workdir)
}

func TestCountSince(t *testing.T) {
	s := openTempStore(t)

	seedN(t, s, 5, withSession("session-A"))
	seedN(t, s, 3, withSession("session-B"))

	now := time.Now().UTC()

	a, err := s.CountSince("session-A", now.Add(-time.Minute))
	require.NoError(t, err)
	require.Equal(t, 5, a)

	b, err := s.CountSince("session-B", now.Add(-time.Minute))
	require.NoError(t, err)
	require.Equal(t, 3, b)

	c, err := s.CountSince("session-C", now.Add(-time.Minute))
	require.NoError(t, err)
	require.Equal(t, 0, c)
}

func TestGetEvent(t *testing.T) {
	s := openTempStore(t)
	in := makeEvent(
		withToolName("shell"),
		withBinary("git"),
		withToolInput(map[string]any{"command": "git status --short"}),
	)
	seedEvent(t, s, in)

	got, err := s.GetEvent(1)
	require.NoError(t, err)
	require.Equal(t, 1, got.ID)
	require.Equal(t, "shell", got.ToolName)
	require.Equal(t, "git", got.Binary)
	require.Equal(t, map[string]any{"command": "git status --short"}, got.ToolInput)

	_, err = s.GetEvent(99)
	require.Error(t, err)
}

func TestListEvents_Filters(t *testing.T) {
	tests := []struct {
		name     string
		seed     []eventOpt
		seedMore [][]eventOpt
		query    store.EventQuery
		wantLen  int
		wantTot  int
		assert   func(t *testing.T, rows []store.EventRow)
	}{
		{
			name:     "no filter",
			seedMore: [][]eventOpt{nil, nil, nil},
			query:    store.EventQuery{Limit: 100},
			wantLen:  3,
			wantTot:  3,
		},
		{
			name: "filter by action",
			seedMore: [][]eventOpt{
				{withAction("allow")},
				{withAction("block")},
				{withAction("block")},
			},
			query:   store.EventQuery{Limit: 100, Action: "block"},
			wantLen: 2,
			wantTot: 2,
			assert: func(t *testing.T, rows []store.EventRow) {
				for _, r := range rows {
					require.Equal(t, "block", r.Action)
				}
			},
		},
		{
			name: "filter by tool",
			seedMore: [][]eventOpt{
				{withToolName("shell")},
				{withToolName("file_read")},
			},
			query:   store.EventQuery{Limit: 100, Tool: "shell"},
			wantLen: 1,
			wantTot: 1,
			assert: func(t *testing.T, rows []store.EventRow) {
				require.Equal(t, "shell", rows[0].ToolName)
			},
		},
		{
			name: "filter by binary",
			seedMore: [][]eventOpt{
				{withBinary("rm")},
				{withBinary("git")},
				{withBinary("rm")},
			},
			query:   store.EventQuery{Limit: 100, Binary: "rm"},
			wantLen: 2,
			wantTot: 2,
			assert: func(t *testing.T, rows []store.EventRow) {
				for _, r := range rows {
					require.Equal(t, "rm", r.Binary)
				}
			},
		},
		{
			name: "filter by workdir",
			seedMore: [][]eventOpt{
				{withWorkdir("/home/u/proj")},
				{withWorkdir("/tmp")},
				{withWorkdir("/home/u/proj")},
			},
			query:   store.EventQuery{Limit: 100, Workdir: "/home/u/proj"},
			wantLen: 2,
			wantTot: 2,
			assert: func(t *testing.T, rows []store.EventRow) {
				for _, r := range rows {
					require.Equal(t, "/home/u/proj", r.Workdir)
				}
			},
		},
		{
			name: "action filter matches observe rows via would_action",
			seedMore: [][]eventOpt{
				{withAction("observe"), withWouldAction("block")},
				{withAction("observe"), withWouldAction("allow")},
				{withAction("block")},
			},
			query:   store.EventQuery{Limit: 100, Action: "block"},
			wantLen: 2,
			wantTot: 2,
			assert: func(t *testing.T, rows []store.EventRow) {
				for _, r := range rows {
					require.True(t, r.Action == "block" || r.WouldAction == "block")
				}
			},
		},
		{
			name: "filter by session",
			seedMore: [][]eventOpt{
				{withSession("aaa")},
				{withSession("bbb")},
				{withSession("aaa")},
			},
			query:   store.EventQuery{Limit: 100, Session: "aaa"},
			wantLen: 2,
			wantTot: 2,
			assert: func(t *testing.T, rows []store.EventRow) {
				for _, r := range rows {
					require.Equal(t, "aaa", r.Session)
				}
			},
		},
		{
			name:     "sinceID limits rows while total counts all matches",
			seedMore: [][]eventOpt{{withBinary("git")}, nil, {withBinary("git")}, nil, {withBinary("git")}},
			query:    store.EventQuery{Limit: 1, SinceID: 2, Binary: "git"},
			wantLen:  1,
			wantTot:  3,
			assert: func(t *testing.T, rows []store.EventRow) {
				require.Equal(t, 3, rows[0].ID)
			},
		},
		{
			name:     "limit caps result count",
			seedMore: [][]eventOpt{nil, nil, nil, nil, nil},
			query:    store.EventQuery{Limit: 2},
			wantLen:  2,
			wantTot:  5,
		},
		{
			name:     "offset skips first rows",
			seedMore: [][]eventOpt{nil, nil, nil, nil, nil},
			query:    store.EventQuery{Limit: 2, Offset: 2},
			wantLen:  2,
			wantTot:  5,
		},
		{
			name: "search in tool_input",
			seedMore: [][]eventOpt{
				{withToolInput(map[string]any{"command": "rm /tmp/x"})},
				{withToolInput(map[string]any{"command": "ls -la"})},
			},
			query:   store.EventQuery{Limit: 100, Search: "rm"},
			wantLen: 1,
			wantTot: 1,
		},
		{
			name: "search in tool_name",
			seedMore: [][]eventOpt{
				{withToolName("shell")},
				{withToolName("file_read")},
			},
			query:   store.EventQuery{Limit: 100, Search: "shell"},
			wantLen: 1,
			wantTot: 1,
		},
		{
			name:     "sort timestamp asc",
			seedMore: [][]eventOpt{nil, nil, nil},
			query:    store.EventQuery{Limit: 100, SortCol: "timestamp", SortOrder: "asc"},
			wantLen:  3,
			wantTot:  3,
			assert: func(t *testing.T, rows []store.EventRow) {
				require.Less(t, rows[0].ID, rows[1].ID)
				require.Less(t, rows[1].ID, rows[2].ID)
			},
		},
		{
			name: "sort by binary desc",
			seedMore: [][]eventOpt{
				{withBinary("a")},
				{withBinary("b")},
				{withBinary("c")},
			},
			query:   store.EventQuery{Limit: 100, SortCol: "binary", SortOrder: "desc"},
			wantLen: 3,
			wantTot: 3,
			assert: func(t *testing.T, rows []store.EventRow) {
				require.Equal(t, "c", rows[0].Binary)
				require.Equal(t, "b", rows[1].Binary)
				require.Equal(t, "a", rows[2].Binary)
			},
		},
		{
			name:     "invalid sort col falls back to id desc",
			seedMore: [][]eventOpt{nil, nil, nil},
			query:    store.EventQuery{Limit: 100, SortCol: "garbage", SortOrder: "asc"},
			wantLen:  3,
			wantTot:  3,
			assert: func(t *testing.T, rows []store.EventRow) {
				require.Greater(t, rows[0].ID, rows[1].ID)
				require.Greater(t, rows[1].ID, rows[2].ID)
			},
		},
		{
			name: "combined action and tool filters",
			seedMore: [][]eventOpt{
				{withToolName("shell"), withAction("block")},
				{withToolName("shell"), withAction("allow")},
				{withToolName("file_read"), withAction("block")},
			},
			query:   store.EventQuery{Limit: 100, Action: "block", Tool: "shell"},
			wantLen: 1,
			wantTot: 1,
			assert: func(t *testing.T, rows []store.EventRow) {
				require.Equal(t, "shell", rows[0].ToolName)
				require.Equal(t, "block", rows[0].Action)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := openTempStore(t)
			for _, opts := range tc.seedMore {
				seedEvent(t, s, makeEvent(opts...))
			}

			rows, total, err := s.ListEvents(tc.query)
			require.NoError(t, err)
			require.Equal(t, tc.wantTot, total)
			require.Len(t, rows, tc.wantLen)
			if tc.assert != nil {
				tc.assert(t, rows)
			}
		})
	}
}
