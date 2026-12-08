package domain

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
)

func WriteJSONL[T any](w io.Writer, items []T) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	for _, item := range items {
		if err := encoder.Encode(item); err != nil {
			return err
		}
	}
	return nil
}

func ReadJSONL[T any](r io.Reader) ([]T, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var items []T
	for scanner.Scan() {
		if len(scanner.Bytes()) == 0 {
			continue
		}
		var item T
		if err := json.Unmarshal(scanner.Bytes(), &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, scanner.Err()
}

type SubmissionSummary struct{ Submitted, SuccessAndQuality, Failed, TimedOut int }

func SummarizeSubmissions(results []TaskResult) SubmissionSummary {
	s := SubmissionSummary{Submitted: len(results)}
	for _, r := range results {
		if r.Success && r.QualityPass {
			s.SuccessAndQuality++
		} else {
			s.Failed++
		}
		if r.Timeout {
			s.TimedOut++
		}
	}
	return s
}

func ArtifactDigest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}
