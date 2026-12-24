package clientgen

// sseDecodeFor returns the runtime decoder expression for an event data type.
func sseDecodeFor(goType string) string {
	switch goType {
	case "string":
		return "zhsse.String"
	case "[]byte":
		return "zhsse.Bytes"
	default:
		return "zhsse.JSON[" + goType + "]"
	}
}
