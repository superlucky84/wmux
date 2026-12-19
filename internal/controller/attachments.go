package controller

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const maxAttachedPayload = 64 << 10

var errAttachmentTooLarge = errors.New("첨부한 지시가 64 KiB를 넘습니다. 출처를 줄여 주세요")

// Attachment is the fixed source the user sees when reviewing a proposal.
type Attachment struct {
	Alias      string     `json:"alias"`
	Member     SessionRef `json:"member"`
	Task       string     `json:"task_run_id"`
	Reply      string     `json:"reply_id"`
	CapturedAt string     `json:"captured_at"`
	Preview    string     `json:"preview"`
}

func attachmentHeader(alias string) string { return "\n\n--- " + alias + "의 답변 ---\n" }

func resolveAttachments(tx *sql.Tx, cid, body string, aliases []string) ([]Attachment, error) {
	var list []Attachment
	seen := map[SessionRef]bool{}
	size := len(body)
	for _, alias := range aliases {
		ref, err := memberByAliasTx(tx, cid, alias)
		if err != nil {
			return nil, err
		}
		if seen[ref] {
			return nil, fmt.Errorf("%s의 답변을 중복 지정했습니다", alias)
		}
		seen[ref] = true
		item := Attachment{Alias: alias, Member: ref}
		var content string
		var truncated bool
		err = tx.QueryRow(`SELECT r.reply_id,r.task_run_id,r.captured_at,r.content,r.truncated
 FROM reply_snapshots r JOIN task_runs t ON t.task_run_id=r.task_run_id
 WHERE t.session_id=? AND t.membership_epoch=? ORDER BY r.captured_at DESC,r.reply_id DESC LIMIT 1`, ref.SessionID, ref.Epoch).Scan(&item.Reply, &item.Task, &item.CapturedAt, &content, &truncated)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%s에 저장된 답변이 없습니다", alias)
		}
		if err != nil {
			return nil, err
		}
		if truncated || strings.TrimSpace(content) == "" {
			return nil, fmt.Errorf("%s의 답변이 비었거나 일부만 저장되었습니다", alias)
		}
		size += len(attachmentHeader(alias)) + len(content)
		preview := []rune(strings.Join(strings.Fields(content), " "))
		if len(preview) > 120 {
			preview = append(preview[:120], '…')
		}
		item.Preview = string(preview)
		list = append(list, item)
	}
	if size > maxAttachedPayload {
		return list, errAttachmentTooLarge
	}
	return list, nil
}

func storeAttachments(tx *sql.Tx, cid, id string, a ResolvedAction, bodyEdited bool) error {
	if len(a.Attachments) == 0 {
		return nil
	}
	aliases := make([]string, len(a.Attachments))
	for i, item := range a.Attachments {
		aliases[i] = item.Alias
	}
	current, err := resolveAttachments(tx, cid, a.Body, aliases)
	if err != nil {
		if bodyEdited && errors.Is(err, errAttachmentTooLarge) && len(current) == len(a.Attachments) {
			same := true
			for i, item := range a.Attachments {
				if current[i] != item {
					same = false
					break
				}
			}
			if same {
				return fmt.Errorf("%w: %v", ErrInvalid, err)
			}
		}
		return fmt.Errorf("%w: %v", ErrProposalChanged, err)
	}
	for i, item := range a.Attachments {
		if current[i] != item {
			return fmt.Errorf("%w: %s의 첨부 답변이 바뀌었습니다", ErrProposalChanged, item.Alias)
		}
		if _, err := tx.Exec("INSERT INTO instruction_attachments (instruction_id,ordinal,source_alias,reply_id) VALUES (?,?,?,?)", id, i, item.Alias, item.Reply); err != nil {
			return err
		}
	}
	_, err = tx.Exec("UPDATE instructions SET attachment_count=? WHERE instruction_id=?", len(current), id)
	return err
}

// Use only approved immutable replies here, even if a newer reply now exists.
func attachedPayload(tx *sql.Tx, id, body string, count int) (string, bool, error) {
	rows, err := tx.Query(`SELECT a.ordinal,a.source_alias,r.content,r.content_sha256
 FROM instruction_attachments a JOIN reply_snapshots r USING(reply_id)
 WHERE a.instruction_id=? ORDER BY a.ordinal`, id)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	var result strings.Builder
	result.WriteString(body)
	n := 0
	for rows.Next() {
		var pos int
		var alias, content, hash string
		if err := rows.Scan(&pos, &alias, &content, &hash); err != nil {
			return "", false, err
		}
		if pos != n || digest([]byte(content)) != hash {
			return "", false, nil
		}
		result.WriteString(attachmentHeader(alias))
		result.WriteString(content)
		n++
	}
	return result.String(), n == count && result.Len() <= maxAttachedPayload, rows.Err()
}
