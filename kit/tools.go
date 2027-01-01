package kit

// Tools is the list of binaries the kit itself runs, by name: what a
// consumer's wrapper must carry on PATH beside the tools of its own
// verbs. The kit checks a tool against this module's tool set before
// it runs one (internal/tools); a consumer builds its wrapper from its
// own tools.json, and a test there holds that file a superset of this
// list — the two repositories have no other seam. TestToolsIsTheSource
// holds this list equal to the calls in the kit's source.
func Tools() []string { return []string{"git", "sops"} }
