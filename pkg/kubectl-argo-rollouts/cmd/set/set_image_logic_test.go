package set

// Which containers of a pod template `set image` gives the image to. The
// function is called with an object; there is no client and no cluster.

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

var containerLists = []string{"initContainers", "containers", "ephemeralContainers"}

// imagesOf lists the containers of an object's pod template in their order,
// one line each: the list the container is in, its name, its image.
//
//	initContainers/guestbook=argoproj/rollouts-demo:blue
//	containers/foo=alpine:3.8
func imagesOf(t *testing.T, obj *unstructured.Unstructured) []string {
	t.Helper()
	lines := []string{}
	for _, list := range containerLists {
		containers, _, err := unstructured.NestedSlice(obj.Object, "spec", "template", "spec", list)
		require.NoError(t, err)
		for _, c := range containers {
			container := c.(map[string]any)
			lines = append(lines, fmt.Sprintf("%s/%v=%v", list, container["name"], container["image"]))
		}
	}
	return lines
}

// withoutImages is a copy of the object in which no container has an image:
// what must be the same before and after an image is set.
func withoutImages(t *testing.T, obj *unstructured.Unstructured) map[string]any {
	t.Helper()
	stripped := obj.DeepCopy()
	for _, list := range containerLists {
		containers, found, err := unstructured.NestedFieldNoCopy(stripped.Object, "spec", "template", "spec", list)
		require.NoError(t, err)
		if !found {
			continue
		}
		for _, c := range containers.([]any) {
			delete(c.(map[string]any), "image")
		}
	}
	return stripped.Object
}

func TestContainersThatGetTheImage(t *testing.T) {
	// The template of the two old tests of the command, with fields around the
	// containers that the plugin's own types may not know.
	const threeLists = `
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: guestbook
  namespace: default
  resourceVersion: "41"
spec:
  replicas: 3
  aFieldOfANewerRollout: {keep: me}
  template:
    metadata:
      labels: {app: guestbook}
    spec:
      initContainers:
      - name: guestbook
        image: argoproj/rollouts-demo:blue
        command: [sh, -c, "true"]
      containers:
      - name: foo
        image: alpine:3.8
      - name: guestbook
        image: argoproj/rollouts-demo:blue
        ports:
        - containerPort: 8080
      - name: bar
        image: alpine:3.8
      ephemeralContainers:
      - name: guestbook
        image: argoproj/rollouts-demo:blue
        targetContainerName: foo
`
	// The template of the old test of a container that is not found.
	const containersOnly = `
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: guestbook
spec:
  template:
    spec:
      containers:
      - name: guestbook
        image: argoproj/rollouts-demo:blue
`
	const noTemplate = `
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: guestbook
spec:
  workloadRef: {apiVersion: apps/v1, kind: Deployment, name: guestbook}
`
	const templateIsNoObject = `
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: guestbook
spec:
  template: not-an-object
`
	for _, row := range []struct {
		name      string
		object    string
		container string
		image     string
		images    []string
		err       string
	}{
		{
			// TestSetImageCmd.
			name:   "a name: the container of that name in each of the three lists, and no other",
			object: threeLists, container: "guestbook", image: "argoproj/rollouts-demo:NEWIMAGE",
			images: []string{
				"initContainers/guestbook=argoproj/rollouts-demo:NEWIMAGE",
				"containers/foo=alpine:3.8",
				"containers/guestbook=argoproj/rollouts-demo:NEWIMAGE",
				"containers/bar=alpine:3.8",
				"ephemeralContainers/guestbook=argoproj/rollouts-demo:NEWIMAGE",
			},
		},
		{
			// TestSetImageCmdStar.
			name:   "a star: every container of the three lists",
			object: threeLists, container: "*", image: "argoproj/rollouts-demo:NEWIMAGE",
			images: []string{
				"initContainers/guestbook=argoproj/rollouts-demo:NEWIMAGE",
				"containers/foo=argoproj/rollouts-demo:NEWIMAGE",
				"containers/guestbook=argoproj/rollouts-demo:NEWIMAGE",
				"containers/bar=argoproj/rollouts-demo:NEWIMAGE",
				"ephemeralContainers/guestbook=argoproj/rollouts-demo:NEWIMAGE",
			},
		},
		{
			name:   "a name that only one list has",
			object: threeLists, container: "bar", image: "alpine:3.20",
			images: []string{
				"initContainers/guestbook=argoproj/rollouts-demo:blue",
				"containers/foo=alpine:3.8",
				"containers/guestbook=argoproj/rollouts-demo:blue",
				"containers/bar=alpine:3.20",
				"ephemeralContainers/guestbook=argoproj/rollouts-demo:blue",
			},
		},
		{
			name:   "a template that has only the containers list",
			object: containersOnly, container: "guestbook", image: "argoproj/rollouts-demo:yellow",
			images: []string{"containers/guestbook=argoproj/rollouts-demo:yellow"},
		},
		{
			// What the code does: `set image NAME guestbook=` is not refused as
			// a usage error, the container is given an empty image.
			name:   "an empty image: it is set",
			object: containersOnly, container: "guestbook", image: "",
			images: []string{"containers/guestbook="},
		},
		{
			// TestSetImageCmdContainerNotFound.
			name:   "a name that is in none of the lists",
			object: containersOnly, container: "typo", image: "argoproj/rollouts-demo:yellow",
			err: `unable to find container named "typo"`,
		},
		{
			name:   "a name that differs only by its case",
			object: threeLists, container: "Guestbook", image: "argoproj/rollouts-demo:yellow",
			err: `unable to find container named "Guestbook"`,
		},
		{
			// What the code does: `set image NAME =IMAGE` is not refused as a
			// usage error either; a container without a name is looked for.
			name:   "an empty name",
			object: threeLists, container: "", image: "argoproj/rollouts-demo:yellow",
			err: `unable to find container named ""`,
		},
		{
			name:   "an object without a template, a star",
			object: noTemplate, container: "*", image: "argoproj/rollouts-demo:yellow",
			err: `unable to find container named "*"`,
		},
		{
			name:   "a template that is no object",
			object: templateIsNoObject, container: "guestbook", image: "argoproj/rollouts-demo:yellow",
			err: `.spec.template.spec accessor error: not-an-object is of the type string, expected map[string]interface{}`,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			given := unstructuredutil.StrToUnstructuredUnsafe(row.object)
			before := given.DeepCopy()

			got, err := newRolloutSetImage(given, row.container, row.image)

			assert.Equal(t, before.Object, given.Object, "the object that was given is not written to")
			if row.err != "" {
				assert.EqualError(t, err, row.err)
				assert.Nil(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, row.images, imagesOf(t, got))
			assert.Equal(t, withoutImages(t, before), withoutImages(t, got), "nothing but images differs from the object that was given")
		})
	}
}
