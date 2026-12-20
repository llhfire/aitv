package oneclick

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

var errReplicaLimit = errors.New("整片复刻报价超过本次积分上限")

// Only an empty body means manual confirmation. A malformed limit must
// never fall back to the unbounded, manually reviewed request.
func readReplicaLimit(body io.Reader) (*int64, error) {
	raw, err := io.ReadAll(body)
	if err != nil {
		return nil, ErrInvalid
	}
	if len(raw) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') || !dec.More() {
		return nil, ErrInvalid
	}
	key, err := dec.Token()
	var limit *int64
	if err != nil || key != "maxCredits" || dec.Decode(&limit) != nil || limit == nil || *limit < 0 || dec.More() {
		return nil, ErrInvalid
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return nil, ErrInvalid
	}
	return limit, nil
}

func (offer *BudgetQuote) supportsReplicaLimit() bool {
	var in replicaInput
	return offer.Total >= 0 && offer.Kind == "ad-reference" && json.Unmarshal([]byte(offer.Input), &in) == nil &&
		in.ReferenceMode == "replica" && in.Parent == "" && len(in.Shots) > 0
}

func (offer *BudgetQuote) checkReplicaLimit(limit *int64) error {
	if limit == nil {
		return nil
	}
	if *limit < 0 || !offer.supportsReplicaLimit() {
		return ErrInvalid
	}
	if offer.Total > *limit {
		return errReplicaLimit
	}
	return nil
}
