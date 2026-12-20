package oneclick

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

// A malformed batch must not contribute even its apparently valid rows.
func postHitBatch(ctx context.Context, client *http.Client, target, secret string, payload []byte, batch []editHitFrame) ([]hitFrameResult, error) {
	content, err := postVisionRequest(ctx, client, target, secret, payload, true)
	if err != nil {
		return nil, err
	}
	part, err := decodeHitResults(content, batch, true)
	if err != nil {
		return nil, inspectionBody
	}
	if _, err = editReviewVerdict(batch, part); err != nil {
		return nil, inspectionBody
	}
	return part, nil
}
func completedReview(err error) string {
	var partial *interruptedInspection
	if errors.As(err, &partial) && len(partial.findings) > 0 {
		return "已完成批次 · " + truncateUTF8(strings.Join(partial.findings, "、"), 1750)
	}
	return ""
}
func incompleteReview(frames []editHitFrame, results []hitFrameResult, cause error) (EditReviewResult, error) {
	var done []editHitFrame
	var rows []hitFrameResult
	for i, row := range results {
		if row.Index > 0 {
			done = append(done, frames[i])
			rows = append(rows, row)
		}
	}
	if len(rows) > 0 {
		partial, check := editReviewVerdict(done, rows)
		if check == nil && len(partial.Issues) > 0 {
			return EditReviewResult{Issues: partial.Issues}, &interruptedInspection{cause: cause, findings: partial.Issues}
		}
	}
	return EditReviewResult{}, cause
}
