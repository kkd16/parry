package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/shellparse"
)

type Event struct {
	ToolName    string
	ToolInput   map[string]any
	Action      string
	WouldAction string
	Session     string
	Mode        string
	RawName     string
	Binary      string
	File        string
	Workdir     string
}

type EventRow struct {
	ID          int            `json:"id"`
	Timestamp   string         `json:"timestamp"`
	ToolName    string         `json:"tool_name"`
	ToolInput   map[string]any `json:"tool_input"`
	Action      string         `json:"action"`
	WouldAction string         `json:"would_action"`
	Session     string         `json:"session"`
	Mode        string         `json:"mode"`
	RawName     string         `json:"raw_name"`
	Binary      string         `json:"binary"`
	File        string         `json:"file"`
	Workdir     string         `json:"workdir"`
}

func NewEvent(tc *check.ToolCall, action, mode string) Event {
	e := Event{
		ToolName:  string(tc.Tool),
		ToolInput: tc.ToolInput,
		Action:    action,
		Session:   Session(),
		Mode:      mode,
		RawName:   tc.RawName,
		Workdir:   Workdir(),
	}
	if workdir, _ := tc.ToolInput["workdir"].(string); tc.Tool != check.ToolUnknown && filepath.IsAbs(workdir) {
		e.Workdir = workdir
	}
	if cmd, ok := tc.ToolInput["command"].(string); ok && cmd != "" {
		cmds := shellparse.Parse(cmd)
		if len(cmds) > 0 {
			e.Binary = cmds[0].Binary
		}
	}
	if p, ok := tc.ToolInput["path"].(string); ok {
		e.File = p
	} else if tc.Tool == check.ToolFileEdit {
		if paths := check.PathList(tc.ToolInput["paths"]); len(paths) > 0 {
			e.File = paths[0]
		}
	}
	return e
}

var allowedSortCols = map[string]string{
	"timestamp":    "timestamp",
	"tool_name":    "tool_name",
	"action":       "action",
	"would_action": "would_action",
	"mode":         "mode",
	"raw_name":     "raw_name",
	"binary":       "binary",
	"file":         "file",
	"workdir":      "workdir",
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (s *Store) RecordEvent(e Event) error {
	return recordEvent(s.db, e)
}

type eventWriter interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func recordEvent(db eventWriter, e Event) error {
	inputJSON, err := json.Marshal(e.ToolInput)
	if err != nil {
		return fmt.Errorf("marshaling tool_input: %w", err)
	}

	_, err = db.Exec(
		`INSERT INTO events (timestamp, tool_name, tool_input, action, would_action, session, mode, raw_name, binary, file, workdir)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		time.Now().UTC().Format(time.RFC3339),
		e.ToolName,
		string(inputJSON),
		e.Action,
		e.WouldAction,
		e.Session,
		e.Mode,
		e.RawName,
		e.Binary,
		e.File,
		e.Workdir,
	)
	if err != nil {
		return fmt.Errorf("inserting event: %w", err)
	}
	return nil
}

func (s *Store) RecordEventWithLimit(e Event, window time.Duration, limit int, onExceed string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("starting rate limit transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	since := time.Now().UTC().Add(-window).Format(time.RFC3339)
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM events WHERE session = ? AND timestamp >= ?`, e.Session, since).Scan(&count); err != nil {
		return 0, fmt.Errorf("counting events: %w", err)
	}
	if count >= limit {
		e.Action = onExceed
	}
	if err := recordEvent(tx, e); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("committing rate limit transaction: %w", err)
	}
	return count, nil
}

func (s *Store) GetEvent(id int) (*EventRow, error) {
	row := s.db.QueryRow(
		`SELECT id, timestamp, tool_name, tool_input, action, would_action, session, mode, raw_name, binary, file, workdir
		 FROM events WHERE id = ?`,
		id,
	)
	ev, err := scanEvent(row)
	if err != nil {
		return nil, err
	}
	return &ev, nil
}

type EventQuery struct {
	Limit, Offset, SinceID int
	Action, Tool, Binary   string
	Session, Workdir       string
	SortCol, SortOrder     string
	Search                 string
}

func (s *Store) ListEvents(q EventQuery) ([]EventRow, int, error) {
	where := ""
	var args []any

	if q.Action != "" {
		where += " AND (action = ? OR would_action = ?)"
		args = append(args, q.Action, q.Action)
	}
	if q.Tool != "" {
		where += " AND tool_name = ?"
		args = append(args, q.Tool)
	}
	if q.Binary != "" {
		where += " AND binary = ?"
		args = append(args, q.Binary)
	}
	if q.Session != "" {
		where += " AND session = ?"
		args = append(args, q.Session)
	}
	if q.Workdir != "" {
		where += " AND workdir = ?"
		args = append(args, q.Workdir)
	}
	if q.Search != "" {
		where += ` AND (tool_input LIKE :search ESCAPE '\' OR tool_name LIKE :search ESCAPE '\'
			OR session LIKE :search ESCAPE '\' OR raw_name LIKE :search ESCAPE '\'
			OR binary LIKE :search ESCAPE '\' OR file LIKE :search ESCAPE '\'
			OR workdir LIKE :search ESCAPE '\')`
		like := "%" + likeEscaper.Replace(q.Search) + "%"
		args = append(args, sql.Named("search", like))
	}

	var total int
	countQ := "SELECT COUNT(*) FROM events WHERE 1=1" + where
	if err := s.db.QueryRow(countQ, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting events: %w", err)
	}

	orderClause := "id DESC"
	if col, ok := allowedSortCols[q.SortCol]; ok {
		dir := "DESC"
		if q.SortOrder == "asc" {
			dir = "ASC"
		}
		orderClause = col + " " + dir + ", id " + dir
	}

	var query string
	var rowArgs []any
	if q.SinceID > 0 {
		query = "SELECT id, timestamp, tool_name, tool_input, action, would_action, session, mode, raw_name, binary, file, workdir FROM events WHERE 1=1" + where + " AND id > ? ORDER BY id ASC LIMIT ?"
		rowArgs = append(args, q.SinceID, q.Limit)
	} else {
		query = "SELECT id, timestamp, tool_name, tool_input, action, would_action, session, mode, raw_name, binary, file, workdir FROM events WHERE 1=1" + where + " ORDER BY " + orderClause + " LIMIT ? OFFSET ?"
		rowArgs = append(args, q.Limit, q.Offset)
	}
	rows, err := s.db.Query(query, rowArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("querying events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var result []EventRow
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, 0, err
		}
		result = append(result, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating events: %w", err)
	}

	return result, total, nil
}

type eventScanner interface {
	Scan(dest ...any) error
}

func scanEvent(scanner eventScanner) (EventRow, error) {
	var ev EventRow
	var inputJSON string
	if err := scanner.Scan(&ev.ID, &ev.Timestamp, &ev.ToolName, &inputJSON, &ev.Action, &ev.WouldAction, &ev.Session, &ev.Mode, &ev.RawName, &ev.Binary, &ev.File, &ev.Workdir); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return EventRow{}, err
		}
		return EventRow{}, fmt.Errorf("scanning event: %w", err)
	}
	if err := json.Unmarshal([]byte(inputJSON), &ev.ToolInput); err != nil {
		log.Printf("warning: malformed tool_input JSON for event %d: %v", ev.ID, err)
		ev.ToolInput = map[string]any{"raw": inputJSON}
	}
	return ev, nil
}
