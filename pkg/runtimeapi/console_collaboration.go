package runtimeapi

import "time"

type ConsoleBoardPost struct {
	ID        string    `json:"id"`
	ThreadID  string    `json:"thread_id"`
	Store     string    `json:"store"`
	Author    string    `json:"author"`
	Subject   string    `json:"subject"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type ConsoleBoardPage struct {
	Stores     []string           `json:"stores"`
	Posts      []ConsoleBoardPost `json:"posts"`
	NextCursor string             `json:"next_cursor"`
	Thread     *ConsoleBoardPost  `json:"thread,omitempty"`
}

type ConsoleMemoryRecord struct {
	RecordID      string                  `json:"record_id"`
	Store         string                  `json:"store"`
	Path          string                  `json:"path"`
	Author        string                  `json:"author"`
	Snippet       string                  `json:"snippet,omitempty"`
	Text          string                  `json:"text,omitempty"`
	TextTruncated bool                    `json:"text_truncated,omitempty"`
	Revision      int                     `json:"revision"`
	UpdatedAt     time.Time               `json:"updated_at"`
	History       []ConsoleMemoryRevision `json:"history"`
}

type ConsoleMemoryRevision struct {
	Revision  int       `json:"revision"`
	Author    string    `json:"author"`
	CreatedAt time.Time `json:"created_at"`
}

type ConsoleMemoryPage struct {
	Stores     []string              `json:"stores"`
	Records    []ConsoleMemoryRecord `json:"records"`
	NextCursor string                `json:"next_cursor"`
}
