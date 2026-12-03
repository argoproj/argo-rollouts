package undo

// Which revision an undo goes to, and what it writes to get there. The
// functions are called with objects; where the code lists ReplicaSets the test
// gives it the list. There is no client and no cluster.

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/info/testdata"
	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

const guestbookUID = "0f7c2d9e-guestbook"

// guestbook is the Rollout of the rows that do not use the files of
// info/testdata, as the dynamic client hands it over. The selector is the
// text of spec.selector.
func guestbook(selector string) *unstructured.Unstructured {
	return unstructuredutil.StrToUnstructuredUnsafe(fmt.Sprintf(`
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: guestbook
  namespace: prod
  uid: %s
spec:
  selector: %s
`, guestbookUID, selector))
}

// replicaSet is a ReplicaSet that the guestbook Rollout controls, with the
// revision annotation given; an empty revision means no annotation.
func replicaSet(name, revision string, change ...func(*appsv1.ReplicaSet)) *appsv1.ReplicaSet {
	rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{
		Name:      name,
		Namespace: "prod",
		OwnerReferences: []metav1.OwnerReference{{
			APIVersion: "argoproj.io/v1alpha1", Kind: "Rollout", Name: "guestbook", UID: guestbookUID, Controller: ptr.To(true),
		}},
	}}
	if revision != "" {
		rs.Annotations = map[string]string{"rollout.argoproj.io/revision": revision}
	}
	for _, c := range change {
		c(rs)
	}
	return rs
}

func ownedBy(uid string) func(*appsv1.ReplicaSet) {
	return func(rs *appsv1.ReplicaSet) { rs.OwnerReferences[0].UID = types.UID(uid) }
}

func ownerIsNoController(rs *appsv1.ReplicaSet) { rs.OwnerReferences[0].Controller = nil }

func noOwner(rs *appsv1.ReplicaSet) { rs.OwnerReferences = nil }

// canaryDemo is the first Rollout of info/testdata/canary, as the dynamic
// client would hand it over, and the three ReplicaSets of that directory: of
// revision 31 (the Rollout's current template), 30 and 29.
func canaryDemo(t *testing.T) (*unstructured.Unstructured, []*appsv1.ReplicaSet) {
	t.Helper()
	objs := testdata.NewCanaryRollout()
	require.Equal(t, "canary-demo", objs.Rollouts[0].Name)
	ro, err := runtime.DefaultUnstructuredConverter.ToUnstructured(objs.Rollouts[0])
	require.NoError(t, err)
	return &unstructured.Unstructured{Object: ro}, objs.ReplicaSets
}

func TestRevisionAnUndoGoesTo(t *testing.T) {
	const matchApp = `{matchLabels: {app: guestbook}}`
	canary, canaryReplicaSets := canaryDemo(t)

	for _, row := range []struct {
		name    string
		rollout *unstructured.Unstructured
		// What the list returns, in this order, or the error it returns.
		listed     []*appsv1.ReplicaSet
		listErr    error
		toRevision int64
		// The namespace and the label selector the ReplicaSets were asked for
		// with, or notAsked.
		asked  string
		chosen string
		err    string
	}{
		// The objects of info/testdata/canary, which the old tests used.
		{
			// TestUndoCmd.
			name:    "no revision asked for: the second highest, 30 of 31, 30 and 29",
			rollout: canary, listed: canaryReplicaSets, toRevision: 0,
			asked: "jesse-test: app=canary-demo", chosen: "canary-demo-877894d5b",
		},
		{
			// TestUndoCmdToRevision.
			name:    "revision 29: the ReplicaSet with that revision",
			rollout: canary, listed: canaryReplicaSets, toRevision: 29,
			asked: "jesse-test: app=canary-demo", chosen: "canary-demo-859c99b45c",
		},
		{
			// The revision of TestUndoCmdToRevisionSkipCurrent.
			name:    "revision 31, the one the Rollout is at: its ReplicaSet",
			rollout: canary, listed: canaryReplicaSets, toRevision: 31,
			asked: "jesse-test: app=canary-demo", chosen: "canary-demo-65fb5ffc84",
		},
		{
			// TestUndoCmdToRevisionNotFoundError.
			name:    "a revision no ReplicaSet has",
			rollout: canary, listed: canaryReplicaSets, toRevision: 1,
			asked: "jesse-test: app=canary-demo",
			err:   "unable to find specified revision 1 in history",
		},
		{
			// TestUndoCmdNoRevisionError.
			name:    "a Rollout without ReplicaSets",
			rollout: guestbook(matchApp), listed: nil, toRevision: 0,
			asked: "prod: app=guestbook",
			err:   `no revision found for rollout "guestbook"`,
		},

		// The second highest revision, whatever the order of the list.
		{
			name:    "listed 1, 2, 3: revision 2",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("one", "1"), replicaSet("two", "2"), replicaSet("three", "3")},
			asked:  "prod: app=guestbook", chosen: "two",
		},
		{
			name:    "listed 3, 2, 1: revision 2",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("three", "3"), replicaSet("two", "2"), replicaSet("one", "1")},
			asked:  "prod: app=guestbook", chosen: "two",
		},
		{
			name:    "listed 3, 1, 2: revision 2",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("three", "3"), replicaSet("one", "1"), replicaSet("two", "2")},
			asked:  "prod: app=guestbook", chosen: "two",
		},
		{
			name:    "listed 2, 3, 1: revision 2",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("two", "2"), replicaSet("three", "3"), replicaSet("one", "1")},
			asked:  "prod: app=guestbook", chosen: "two",
		},
		{
			name:    "revisions are compared as numbers: of 9, 10 and 11 it is 10",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("nine", "9"), replicaSet("eleven", "11"), replicaSet("ten", "10")},
			asked:  "prod: app=guestbook", chosen: "ten",
		},
		{
			name:    "two revisions: the lower",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("seven", "7"), replicaSet("four", "4")},
			asked:  "prod: app=guestbook", chosen: "four",
		},
		{
			name:    "one revision, none asked for: there is nothing to go back to",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("one", "1")},
			asked:  "prod: app=guestbook",
			err:    `no revision found for rollout "guestbook"`,
		},
		{
			name:    "one revision, and it is the one asked for",
			rollout: guestbook(matchApp), toRevision: 1,
			listed: []*appsv1.ReplicaSet{replicaSet("one", "1")},
			asked:  "prod: app=guestbook", chosen: "one",
		},
		{
			name:    "two ReplicaSets of the revision asked for: the first that is listed",
			rollout: guestbook(matchApp), toRevision: 2,
			listed: []*appsv1.ReplicaSet{replicaSet("three", "3"), replicaSet("two-a", "2"), replicaSet("two-b", "2")},
			asked:  "prod: app=guestbook", chosen: "two-a",
		},
		{
			name:    "two ReplicaSets of the second highest revision: the first that is listed",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("three", "3"), replicaSet("two-a", "2"), replicaSet("two-b", "2")},
			asked:  "prod: app=guestbook", chosen: "two-a",
		},
		{
			// What the code does. Two ReplicaSets with the highest revision
			// count as the highest and the second highest.
			name:    "two ReplicaSets of the highest revision: the second of them, not the revision below",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("three-a", "3"), replicaSet("three-b", "3"), replicaSet("two", "2")},
			asked:  "prod: app=guestbook", chosen: "three-b",
		},

		// ReplicaSets that are no revision of the Rollout.
		{
			name:    "a ReplicaSet of another Rollout with the same labels is not counted",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("three", "3"), replicaSet("others", "2", ownedBy("another-uid")), replicaSet("one", "1")},
			asked:  "prod: app=guestbook", chosen: "one",
		},
		{
			name:    "nor is one the Rollout owns without controlling it, or one without an owner",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("five", "5"), replicaSet("four", "4", ownerIsNoController), replicaSet("three", "3", noOwner), replicaSet("two", "2")},
			asked:  "prod: app=guestbook", chosen: "two",
		},
		{
			name:    "the revision asked for is that of another Rollout's ReplicaSet",
			rollout: guestbook(matchApp), toRevision: 2,
			listed: []*appsv1.ReplicaSet{replicaSet("three", "3"), replicaSet("others", "2", ownedBy("another-uid"))},
			asked:  "prod: app=guestbook",
			err:    "unable to find specified revision 2 in history",
		},
		{
			name:    "a revision annotation that is no number is passed over",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("three", "3"), replicaSet("odd", "two"), replicaSet("one", "1")},
			asked:  "prod: app=guestbook", chosen: "one",
		},
		{
			name:    "a ReplicaSet whose revision is no number, and one other: there is nothing to go back to",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("three", "3"), replicaSet("odd", "two")},
			asked:  "prod: app=guestbook",
			err:    `no revision found for rollout "guestbook"`,
		},
		{
			// What the code does. A ReplicaSet without the annotation counts
			// as revision 0, so it can be what an undo goes back to.
			name:    "a ReplicaSet without the revision annotation counts as revision 0",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("unnumbered", ""), replicaSet("five", "5")},
			asked:  "prod: app=guestbook", chosen: "unnumbered",
		},
		{
			name:    "and so is below revision 1",
			rollout: guestbook(matchApp), toRevision: 0,
			listed: []*appsv1.ReplicaSet{replicaSet("unnumbered", ""), replicaSet("one", "1"), replicaSet("five", "5")},
			asked:  "prod: app=guestbook", chosen: "one",
		},
		{
			// What the code does. A negative revision is not refused as a
			// wrong argument: it is looked for, not found, and reported with
			// the text for a Rollout that has no history.
			name:    "revision -1: reported as a Rollout without revisions",
			rollout: guestbook(matchApp), toRevision: -1,
			listed: []*appsv1.ReplicaSet{replicaSet("three", "3"), replicaSet("two", "2"), replicaSet("one", "1")},
			asked:  "prod: app=guestbook",
			err:    `no revision found for rollout "guestbook"`,
		},

		// What the ReplicaSets are asked for with.
		{
			name:    "a selector with expressions",
			rollout: guestbook(`{matchLabels: {app: guestbook}, matchExpressions: [{key: tier, operator: In, values: [web, api]}, {key: canary, operator: DoesNotExist}]}`),
			listed:  []*appsv1.ReplicaSet{replicaSet("two", "2"), replicaSet("one", "1")},
			asked:   "prod: app=guestbook,!canary,tier in (api,web)", chosen: "one",
		},
		{
			// A Rollout with a workloadRef has no selector of its own.
			name:    "no selector: every ReplicaSet of the namespace is asked for, and those the Rollout controls are its revisions",
			rollout: guestbook(`null`),
			listed:  []*appsv1.ReplicaSet{replicaSet("others-nine", "9", ownedBy("another-uid")), replicaSet("two", "2"), replicaSet("one", "1")},
			asked:   "prod: ", chosen: "one",
		},
		{
			name:    "an expression that is no object",
			rollout: guestbook(`{matchExpressions: [tier]}`),
			asked:   notAsked,
			err:     "failed to retrieve replica sets from rollout guestbook: unable to retrieve matchExpressions for object, item tier is not a map",
		},
		{
			name:    "an expression whose values are no list",
			rollout: guestbook(`{matchExpressions: [{key: tier, operator: In, values: web}]}`),
			asked:   notAsked,
			err:     "failed to retrieve replica sets from rollout guestbook: unable to retrieve matchExpressions for object: cannot restore slice from string",
		},
		{
			name:    "an expression with an operator that does not exist",
			rollout: guestbook(`{matchExpressions: [{key: tier, operator: Sometimes, values: [web]}]}`),
			asked:   notAsked,
			err:     `failed to retrieve replica sets from rollout guestbook: "Sometimes" is not a valid label selector operator`,
		},
		{
			name:    "the list fails",
			rollout: guestbook(matchApp), listErr: errors.New("the server is currently unable to handle the request"),
			asked: "prod: app=guestbook",
			err:   "failed to retrieve replica sets from rollout guestbook: the server is currently unable to handle the request",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			asked := notAsked
			list := func(namespace string, options metav1.ListOptions) ([]*appsv1.ReplicaSet, error) {
				require.Equal(t, notAsked, asked, "the ReplicaSets are listed once")
				asked = namespace + ": " + options.LabelSelector
				assert.Equal(t, metav1.ListOptions{LabelSelector: options.LabelSelector}, options, "the label selector is the only option")
				return row.listed, row.listErr
			}

			rs, err := rolloutRevision(row.rollout, list, row.toRevision)

			assert.Equal(t, row.asked, asked)
			if row.err != "" {
				assert.EqualError(t, err, row.err)
				assert.Nil(t, rs)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, rs)
			assert.Equal(t, row.chosen, rs.Name)
		})
	}
}

const notAsked = "(not asked)"

// rolloutWithTemplate is a Rollout, as the dynamic client hands it over, with
// the text given as its spec.template; "" is a Rollout without a template.
func rolloutWithTemplate(template string) *unstructured.Unstructured {
	ro := guestbook(`{matchLabels: {app: guestbook}}`)
	if template == "" {
		return ro
	}
	var value any
	if err := yaml.Unmarshal([]byte(template), &value); err != nil {
		panic(err)
	}
	if err := unstructured.SetNestedField(ro.Object, value, "spec", "template"); err != nil {
		panic(err)
	}
	return ro
}

// revisionWithTemplate is a ReplicaSet with the text given as its template,
// read into the type as a list call returns it.
func revisionWithTemplate(t *testing.T, template string) *appsv1.ReplicaSet {
	t.Helper()
	rs := replicaSet("guestbook-859c99b45c", "2")
	require.NoError(t, yaml.UnmarshalStrict([]byte(template), &rs.Spec.Template))
	return rs
}

func TestWhatAnUndoWrites(t *testing.T) {
	// A template as a user writes it into a Rollout.
	const blue = `
metadata:
  labels: {app: guestbook}
spec:
  containers:
  - name: guestbook
    image: argoproj/rollouts-demo:blue
`
	// The same template as it is in the ReplicaSet the controller made from it
	// and the API server stored: with the hash label and the defaults.
	const blueStored = `
metadata:
  labels: {app: guestbook, rollouts-pod-template-hash: 859c99b45c}
spec:
  containers:
  - name: guestbook
    image: argoproj/rollouts-demo:blue
    imagePullPolicy: IfNotPresent
    terminationMessagePath: /dev/termination-log
    terminationMessagePolicy: File
  dnsPolicy: ClusterFirst
  restartPolicy: Always
  schedulerName: default-scheduler
  terminationGracePeriodSeconds: 30
`
	const yellow = `
metadata:
  labels: {app: guestbook}
spec:
  containers:
  - name: guestbook
    image: argoproj/rollouts-demo:yellow
`
	// blue with an environment variable and a second container.
	const blueWithSidecarStored = `
metadata:
  labels: {app: guestbook, rollouts-pod-template-hash: 859c99b45c}
spec:
  containers:
  - name: guestbook
    image: argoproj/rollouts-demo:blue
    env:
    - {name: MODE, value: safe}
  - name: proxy
    image: envoyproxy/envoy:v1.30
`
	const blueWithSidecar = `
metadata:
  labels: {app: guestbook}
spec:
  containers:
  - name: guestbook
    image: argoproj/rollouts-demo:blue
    env:
    - {name: MODE, value: safe}
  - name: proxy
    image: envoyproxy/envoy:v1.30
`
	const patchOfBlueStored = `[{"op":"replace","path":"/spec/template","value":{"metadata":{"labels":{"app":"guestbook"}},"spec":{"containers":[{"name":"guestbook","image":"argoproj/rollouts-demo:blue","resources":{},"terminationMessagePath":"/dev/termination-log","terminationMessagePolicy":"File","imagePullPolicy":"IfNotPresent"}],"restartPolicy":"Always","terminationGracePeriodSeconds":30,"dnsPolicy":"ClusterFirst","schedulerName":"default-scheduler"}}}]`
	const patchOfBlueWithSidecar = `[{"op":"replace","path":"/spec/template","value":{"metadata":{"labels":{"app":"guestbook"}},"spec":{"containers":[{"name":"guestbook","image":"argoproj/rollouts-demo:blue","env":[{"name":"MODE","value":"safe"}],"resources":{}},{"name":"proxy","image":"envoyproxy/envoy:v1.30","resources":{}}]}}}]`

	for _, row := range []struct {
		name string
		// The template the Rollout has now and the template of the ReplicaSet
		// of the revision to go to.
		current, revision string
		toRevision        int64
		skipped           string
		patch             string
		err               string
	}{
		{
			name:    "another image: one JSON patch that replaces the template with the revision's, without the hash label",
			current: yellow, revision: blueStored, toRevision: 2,
			patch: patchOfBlueStored,
		},
		{
			name:    "the Rollout's template has a container the revision has not",
			current: blueWithSidecar, revision: blueStored, toRevision: 2,
			patch: patchOfBlueStored,
		},
		{
			name:    "the Rollout's template is the revision's as the user wrote it: nothing is written",
			current: blue, revision: blueStored, toRevision: 2,
			skipped: "skipped rollback (current template already matches revision 2)",
		},
		{
			name:     "the Rollout's template has the hash label of another revision and is the same otherwise: nothing is written",
			current:  "{metadata: {labels: {app: guestbook, rollouts-pod-template-hash: 65fb5ffc84}}, spec: {containers: [{name: guestbook, image: 'argoproj/rollouts-demo:blue'}]}}",
			revision: blueStored, toRevision: 2,
			skipped: "skipped rollback (current template already matches revision 2)",
		},
		{
			// What the code does: the text has no newline at its end, where
			// "rollout 'NAME' undo" has one, and it says revision 0 when no
			// revision was asked for.
			name:    "nothing is written and no revision was asked for: the text says revision 0",
			current: blue, revision: blueStored, toRevision: 0,
			skipped: "skipped rollback (current template already matches revision 0)",
		},
		{
			// What the code does. The comparison passes over every field the
			// Rollout's template does not have, which is how it sees through
			// the defaults of a stored ReplicaSet. It also passes over what
			// the last update took away: here an environment variable and a
			// container. An undo to the revision that had them says that the
			// template already matches, and writes nothing.
			name:    "the last update only took something away: taken for the same template, nothing is written",
			current: blue, revision: blueWithSidecarStored, toRevision: 2,
			skipped: "skipped rollback (current template already matches revision 2)",
		},
		{
			// What the code does. A Rollout with a workloadRef has no template
			// of its own, and the workload's template is not read: the patch
			// is written whether or not the workload already has the template.
			name:    "a Rollout without a template: always a patch",
			current: "", revision: blueWithSidecarStored, toRevision: 2,
			patch: patchOfBlueWithSidecar,
		},
		{
			name:    "a template that is no object",
			current: "not-an-object", revision: blueStored, toRevision: 2,
			err: ".spec.template accessor error: not-an-object is of the type string, expected map[string]interface{}",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			ro := rolloutWithTemplate(row.current)
			before := ro.DeepCopy()
			rs := revisionWithTemplate(t, row.revision)
			labelsBefore := len(rs.Spec.Template.Labels)

			skipped, patchType, patch, err := undoPatch(ro, rs, row.toRevision)

			assert.Equal(t, before.Object, ro.Object, "the Rollout that was given is not written to")
			if row.err != "" {
				assert.EqualError(t, err, row.err)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, row.skipped, skipped)
			assert.Equal(t, row.patch, string(patch))
			if row.patch == "" {
				assert.Nil(t, patch)
				assert.Empty(t, patchType)
				assert.Len(t, rs.Spec.Template.Labels, labelsBefore, "the ReplicaSet that was given is as it was")
				return
			}
			assert.Equal(t, types.JSONPatchType, patchType)
			// The hash label is taken out of the ReplicaSet that was given, not
			// out of a copy.
			assert.Equal(t, map[string]string{"app": "guestbook"}, rs.Spec.Template.Labels)
		})
	}
}

// The three old tests of an undo of the first Rollout of info/testdata/canary,
// on the objects of that directory.
func TestWhatAnUndoWritesForTheCanaryOfTestdata(t *testing.T) {
	for _, row := range []struct {
		name       string
		replicaSet string
		toRevision int64
		// The image of the template that is written, as the old tests read it,
		// or the text for nothing written.
		image   string
		skipped string
	}{
		// TestUndoCmd.
		{name: "to revision 30", replicaSet: "canary-demo-877894d5b", toRevision: 0, image: "argoproj/rollouts-demo:green"},
		// TestUndoCmdToRevision.
		{name: "to revision 29", replicaSet: "canary-demo-859c99b45c", toRevision: 29, image: "argoproj/rollouts-demo:asdf"},
		// TestUndoCmdToRevisionSkipCurrent.
		{name: "to revision 31, which the Rollout is at", replicaSet: "canary-demo-65fb5ffc84", toRevision: 31, skipped: "skipped rollback (current template already matches revision 31)"},
	} {
		t.Run(row.name, func(t *testing.T) {
			ro, replicaSets := canaryDemo(t)
			var rs *appsv1.ReplicaSet
			for _, candidate := range replicaSets {
				if candidate.Name == row.replicaSet {
					rs = candidate
				}
			}
			require.NotNil(t, rs)
			template := rs.Spec.Template.DeepCopy()

			skipped, patchType, patch, err := undoPatch(ro, rs, row.toRevision)

			require.NoError(t, err)
			assert.Equal(t, row.skipped, skipped)
			if row.skipped != "" {
				assert.Nil(t, patch)
				return
			}
			assert.Equal(t, types.JSONPatchType, patchType)
			// The patch is one operation, and its value is the template of the
			// ReplicaSet but for one label.
			var operations []struct {
				Op    string                 `json:"op"`
				Path  string                 `json:"path"`
				Value corev1.PodTemplateSpec `json:"value"`
			}
			require.NoError(t, json.Unmarshal(patch, &operations))
			require.Len(t, operations, 1)
			assert.Equal(t, "replace", operations[0].Op)
			assert.Equal(t, "/spec/template", operations[0].Path)
			assert.Equal(t, row.image, operations[0].Value.Spec.Containers[0].Image)
			require.Contains(t, template.Labels, "rollouts-pod-template-hash")
			delete(template.Labels, "rollouts-pod-template-hash")
			assert.Equal(t, *template, operations[0].Value)
		})
	}
}
