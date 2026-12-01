package util

import (
	"os"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

// ObjectFromYAML returns a runtime.Object from a yaml string
func ObjectFromYAML(yamlStr string) *unstructured.Unstructured {
	obj := make(map[string]any)
	err := yaml.Unmarshal([]byte(yamlStr), &obj)
	if err != nil {
		panic(err)
	}
	return &unstructured.Unstructured{Object: obj}
}

// ObjectFromPath returns a runtime.Object from the given path. Path is a relative path from source root
func ObjectFromPath(path string) *unstructured.Unstructured {
	path = "../../" + path
	body, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return ObjectFromYAML(string(body))
}
