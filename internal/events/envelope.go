package events

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// InjectCarrier injects the current trace context into the EventEnvelope
// embedded in payload, then marshals the result to JSON. payload must be a
// struct (or *struct) embedding EventEnvelope; values are copied before
// mutation, so the caller's variable is left untouched.
//
// Returns the marshaled body and the carrier map. Returning the carrier
// separately lets the outbox writer persist it without re-parsing the body.
func InjectCarrier(ctx context.Context, payload any) ([]byte, map[string]string, error) {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)

	settable, err := makeSettable(payload)
	if err != nil {
		return nil, nil, err
	}
	if err := setTraceCarrier(settable, carrier); err != nil {
		return nil, nil, err
	}
	body, err := json.Marshal(settable)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal: %w", err)
	}
	return body, carrier, nil
}

// ExtractCarrier pulls the trace_carrier map out of a JSON-encoded event
// envelope without unmarshalling the whole payload. Returns an empty
// MapCarrier if the field is missing — the caller will get a fresh root span.
func ExtractCarrier(body []byte) propagation.MapCarrier {
	var probe struct {
		TraceCarrier map[string]string `json:"trace_carrier"`
	}
	if err := json.Unmarshal(body, &probe); err != nil || probe.TraceCarrier == nil {
		return propagation.MapCarrier{}
	}
	return probe.TraceCarrier
}

// makeSettable returns a pointer to a value we can mutate via reflection.
// If payload is already a non-nil pointer to a struct, it's returned as-is.
// If payload is a struct value, we allocate a new pointer and copy into it.
func makeSettable(payload any) (any, error) {
	v := reflect.ValueOf(payload)
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil, fmt.Errorf("payload is nil pointer")
		}
		return payload, nil
	}
	if v.Kind() != reflect.Struct {
		return nil, fmt.Errorf("payload must be a struct or *struct, got %T", payload)
	}
	p := reflect.New(v.Type())
	p.Elem().Set(v)
	return p.Interface(), nil
}

// setTraceCarrier sets the TraceCarrier field on any pointer to a struct
// that embeds EventEnvelope.
func setTraceCarrier(payload any, carrier map[string]string) error {
	v := reflect.ValueOf(payload)
	if v.Kind() != reflect.Ptr || v.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("payload must be a pointer to a struct embedding EventEnvelope, got %T", payload)
	}
	v = v.Elem()
	envField := v.FieldByName("EventEnvelope")
	if !envField.IsValid() {
		return fmt.Errorf("payload %T does not embed EventEnvelope", payload)
	}
	tcField := envField.FieldByName("TraceCarrier")
	if !tcField.IsValid() || !tcField.CanSet() {
		return fmt.Errorf("payload %T does not have a settable TraceCarrier field", payload)
	}
	tcField.Set(reflect.ValueOf(carrier))
	return nil
}
