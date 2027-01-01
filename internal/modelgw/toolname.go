package modelgw

func NormalizeNamespace(namespace string) string {
	if namespace == "functions" {
		return ""
	}
	return namespace
}

func ProviderToolName(namespace, name string) string {
	namespace = NormalizeNamespace(namespace)
	if namespace == "" {
		return name
	}
	return namespace + "__" + name
}
