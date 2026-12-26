package ir

// ConfigDefault describes a built-in config key's default script value.
type ConfigDefault struct {
	Name  string
	Value string
}

// ScriptConfigDefaults lists config-backed system variables and their
// documented defaults. These are exposed to scripts as $<name> when the key is
// not set in config.if/variables.if.
var ScriptConfigDefaults = []ConfigDefault{
	{Name: "_language", Value: "EN"},
	{Name: "_prompt", Value: "> "},
	{Name: "_tags", Value: "true"},
	{Name: "_debug", Value: "false"},
	{Name: "_describe_room_objects", Value: "true"},
	{Name: "_describe_dropped_objects", Value: "false"},
	{Name: "_mud_describe_room_players", Value: "true"},
	{Name: "_mud_shared_drop_on_logout", Value: "false"},
	{Name: "_ai_mode", Value: "off"},
	{Name: "_message_unknown_command", Value: ""},
	{Name: "_message_empty_input", Value: ""},
	{Name: "_message_inventory_empty", Value: ""},
	{Name: "_message_inventory_header", Value: ""},
	{Name: "_message_contents_empty", Value: ""},
	{Name: "_message_current_room", Value: ""},
	{Name: "_message_mud_disabled", Value: ""},
	{Name: "_message_object_not_found", Value: ""},
	{Name: "_message_cant_do_that", Value: ""},
	{Name: "_message_missing_object", Value: ""},
	{Name: "_message_ambiguous", Value: ""},
	{Name: "_message_ai_resolved", Value: ""},
}

var scriptConfigDefaultMap = func() map[string]string {
	m := make(map[string]string, len(ScriptConfigDefaults))
	for _, d := range ScriptConfigDefaults {
		m[d.Name] = d.Value
	}
	return m
}()

// ScriptConfigDefault returns the documented script-visible default for a
// config-backed system variable.
func ScriptConfigDefault(name string) (string, bool) {
	v, ok := scriptConfigDefaultMap[name]
	return v, ok
}
