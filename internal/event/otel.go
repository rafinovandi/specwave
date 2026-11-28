package event

// OpenTelemetry GenAI mapping (ARCHITECTURE §5, ADR-005).
//
// This file is the only place that knows OTel names. It documents how a
// CrewEvent would be expressed with the GenAI semantic conventions so an
// exporter can be added later without touching the schema. Nothing here
// emits telemetry or opens a connection (NFR-10).
//
//	CrewEvent field          OTel GenAI
//	agent.id                 attribute gen_ai.agent.id
//	agent.type               attribute gen_ai.agent.name
//	agent.spawn … agent.stop span invoke_agent (spawn starts it, stop ends it)

// OTel GenAI names used by the mapping.
const (
	OTelAttrAgentID   = "gen_ai.agent.id"
	OTelAttrAgentName = "gen_ai.agent.name"
	OTelSpanInvoke    = "invoke_agent"
)

var otelAttributes = map[string]string{
	"agent.id":   OTelAttrAgentID,
	"agent.type": OTelAttrAgentName,
}

// OTelSpan describes the span an exporter derives from a pair of kinds.
type OTelSpan struct {
	Name  string // OTel span name
	Start Kind   // kind that opens the span
	End   Kind   // kind that closes it
}

var invokeAgentSpan = OTelSpan{Name: OTelSpanInvoke, Start: KindAgentSpawn, End: KindAgentStop}

// OTelAttribute returns the OTel GenAI attribute for a CrewEvent field given
// by its JSON path (for example "agent.type"), and whether one is mapped.
func OTelAttribute(field string) (string, bool) {
	a, ok := otelAttributes[field]
	return a, ok
}

// OTelAttributes returns the whole field-to-attribute mapping as a fresh map.
func OTelAttributes() map[string]string {
	out := make(map[string]string, len(otelAttributes))
	for k, v := range otelAttributes {
		out[k] = v
	}
	return out
}

// OTelSpanFor returns the span a kind opens or closes, and whether it maps to
// one. agent.spawn and agent.stop both map to the invoke_agent span.
func OTelSpanFor(k Kind) (OTelSpan, bool) {
	if k == invokeAgentSpan.Start || k == invokeAgentSpan.End {
		return invokeAgentSpan, true
	}
	return OTelSpan{}, false
}
