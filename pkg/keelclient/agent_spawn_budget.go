package keelclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	openapi_types "github.com/oapi-codegen/runtime/types"
)

// ErrInvalidBudgetPartition is returned when an AgentSpawnBudgetPartitionInput
// is encoded or decoded with limits that keel-api refuses. The client sends
// nothing in that case.
var ErrInvalidBudgetPartition = errors.New("keelclient: invalid agent spawn budget partition")

// maxPartitionLimit is the largest money or call limit keel-api accepts.
const maxPartitionLimit int64 = 1<<53 - 1

// MarshalJSON refuses a partition that keel-api would refuse. In particular it
// never writes a missing AllocatedUsdMicros as 0, which would mean "no money at
// all". A nil AllocatedCalls is omitted.
func (p AgentSpawnBudgetPartitionInput) MarshalJSON() ([]byte, error) {
	if err := p.validateLimits(); err != nil {
		return nil, err
	}
	type plain AgentSpawnBudgetPartitionInput
	return json.Marshal(plain(p))
}

// UnmarshalJSON is strict, because a field dropped here would be a limit the
// child never gets. It refuses unknown and duplicate names, a missing or null
// allocated_usd_micros, and limits that are not whole JSON numbers in range. A
// null allocated_calls means the same as an omitted one.
func (p *AgentSpawnBudgetPartitionInput) UnmarshalJSON(data []byte) error {
	fields, err := partitionFields(data)
	if err != nil {
		return err
	}
	var decoded AgentSpawnBudgetPartitionInput
	if decoded.BudgetEnvelopeId, err = partitionID(fields, "budget_envelope_id"); err != nil {
		return err
	}
	if decoded.ParentBudgetEnvelopeId, err = partitionID(fields, "parent_budget_envelope_id"); err != nil {
		return err
	}
	if decoded.AllocatedUsdMicros, err = partitionLimit(fields, "allocated_usd_micros"); err != nil {
		return err
	}
	if decoded.AllocatedCalls, err = partitionLimit(fields, "allocated_calls"); err != nil {
		return err
	}
	for name := range fields {
		return invalidPartition("unknown field %q", name)
	}
	if err := decoded.validateLimits(); err != nil {
		return err
	}
	*p = decoded
	return nil
}

func (p AgentSpawnBudgetPartitionInput) validateLimits() error {
	switch money, calls := p.AllocatedUsdMicros, p.AllocatedCalls; {
	case money == nil:
		return invalidPartition("allocated_usd_micros is required; set an explicit 0 for no money at all")
	case *money < 0 || int64(*money) > maxPartitionLimit:
		return invalidPartition("allocated_usd_micros must be from 0 to %d", maxPartitionLimit)
	case calls != nil && (*calls < 1 || int64(*calls) > maxPartitionLimit):
		return invalidPartition("allocated_calls must be from 1 to %d", maxPartitionLimit)
	case *money == 0 && calls == nil:
		return invalidPartition("allocated_usd_micros of 0 requires allocated_calls of at least 1")
	}
	return nil
}

func invalidPartition(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidBudgetPartition, fmt.Sprintf(format, args...))
}

// partitionFields splits a JSON object into its fields. encoding/json alone
// would keep the last of two duplicate names and match names ignoring case.
func partitionFields(data []byte) (map[string]json.RawMessage, error) {
	if !json.Valid(data) {
		return nil, invalidPartition("not valid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if start, err := decoder.Token(); err != nil {
		return nil, err
	} else if start != json.Delim('{') {
		return nil, invalidPartition("must be a JSON object")
	}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name := token.(string) // valid JSON has only string names
		if _, duplicate := fields[name]; duplicate {
			return nil, invalidPartition("duplicate field %q", name)
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		fields[name] = value
	}
	return fields, nil
}

// partitionID removes a required UUID from fields.
func partitionID(fields map[string]json.RawMessage, name string) (id openapi_types.UUID, err error) {
	value, ok := fields[name]
	if !ok || string(value) == "null" {
		return id, invalidPartition("%s is required", name)
	}
	delete(fields, name)
	if err := json.Unmarshal(value, &id); err != nil {
		return id, fmt.Errorf("%w: %s: %w", ErrInvalidBudgetPartition, name, err)
	}
	return id, nil
}

// partitionLimit removes a limit from fields and returns nil if it is missing
// or null. A fraction, an exponent, a string or a boolean is refused; range is
// left to validateLimits.
func partitionLimit(fields map[string]json.RawMessage, name string) (*int, error) {
	value, ok := fields[name]
	delete(fields, name)
	if !ok || string(value) == "null" {
		return nil, nil
	}
	limit, err := strconv.Atoi(string(value))
	if err != nil {
		return nil, invalidPartition("%s must be a whole number, got %s", name, value)
	}
	return &limit, nil
}
