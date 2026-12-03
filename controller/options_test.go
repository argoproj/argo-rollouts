package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/dynamic/dynamicinformer"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/leaderelection/resourcelock"
)

// newTestAPIServer returns an API server that only knows its version: a request for anything else
// is answered with the status of failingPath when its path ends with failingPath, and with a
// 404 NotFound otherwise.
func newTestAPIServer(t *testing.T, failingPath string, status int) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/version":
			fmt.Fprint(w, `{"major":"1","minor":"30","gitVersion":"v1.30.0"}`)
		case failingPath != "" && strings.HasSuffix(r.URL.Path, failingPath):
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","code":%d}`, status)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestNewManagerFromOptions(t *testing.T) {
	for _, analysisOnly := range []bool{false, true} {
		t.Run(fmt.Sprintf("analysisOnly=%v", analysisOnly), func(t *testing.T) {
			server := newTestAPIServer(t, "", 0)
			config := &rest.Config{Host: server.URL}

			opts := DefaultOptions()
			opts.RESTConfig = config
			opts.AnalysisOnly = analysisOnly
			opts.InstanceID = "test"
			cm, err := NewManagerFromOptions(opts)

			require.NoError(t, err)
			require.NotNil(t, cm)
			assert.Equal(t, analysisOnly, cm.onlyAnalysisMode)
			assert.NotNil(t, cm.analysisController)
			assert.Equal(t, !analysisOnly, cm.rolloutController != nil)
			if !analysisOnly {
				// The Manager for all controllers knows its instance ID, which names its Lease,
				// and has a notifications controller. The one for the analysis controller alone
				// is given neither.
				assert.Equal(t, "test", cm.instanceID)
				assert.NotNil(t, cm.notificationsController)
			}
			// The config of the caller is left as it was, without the metrics transport wrapper.
			assert.Equal(t, &rest.Config{Host: server.URL}, config)
		})
	}
}

func TestNewManagerFromOptionsReturnsErrors(t *testing.T) {
	closedServer := newTestAPIServer(t, "", 0)
	closedServer.Close()

	tests := []struct {
		name        string
		restConfig  *rest.Config
		mutate      func(opts *Options)
		expectedErr string
	}{
		{
			name:        "no REST config",
			restConfig:  nil,
			expectedErr: "RESTConfig is required",
		},
		{
			name:        "namespaced mode without a namespace",
			restConfig:  &rest.Config{Host: closedServer.URL},
			mutate:      func(opts *Options) { opts.Namespaced = true },
			expectedErr: "Namespace is required in namespaced mode",
		},
		{
			name:        "instance ID that is not a label value",
			restConfig:  &rest.Config{Host: closedServer.URL},
			mutate:      func(opts *Options) { opts.InstanceID = "not/a/label/value" },
			expectedErr: `invalid instance ID "not/a/label/value"`,
		},
		{
			name:        "API server that cannot be reached",
			restConfig:  &rest.Config{Host: closedServer.URL},
			expectedErr: "connection refused",
		},
		{
			name:        "controller config that cannot be read",
			restConfig:  &rest.Config{Host: newTestAPIServer(t, "/configmaps/argo-rollouts-config", http.StatusInternalServerError).URL},
			expectedErr: "Failed to init config",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := DefaultOptions()
			opts.RESTConfig = tt.restConfig
			if tt.mutate != nil {
				tt.mutate(&opts)
			}
			cm, err := NewManagerFromOptions(opts)

			assert.Nil(t, cm)
			assert.ErrorContains(t, err, tt.expectedErr)
		})
	}
}

// assertShutDown asserts that Run shut a server down: a server that was shut down refuses to
// listen again. One that was not starts to serve here instead of returning, so the answer is
// waited for and not just read.
func assertShutDown(t *testing.T, name string, listenAndServe func() error) {
	t.Helper()
	result := make(chan error, 1)
	go func() { result <- listenAndServe() }()
	select {
	case err := <-result:
		assert.Equal(t, http.ErrServerClosed, err, "the %s server", name)
	case <-time.After(2 * time.Second):
		assert.Fail(t, "the "+name+" server was not shut down: it listens")
	}
}

// runManager runs the manager, with or without leader election, and returns what Run returned.
func runManager(t *testing.T, ctx context.Context, cm *Manager, electOpts *LeaderElectionOptions) error {
	t.Helper()
	opts := DefaultOptions()
	opts.LeaderElection = *electOpts
	errCh := make(chan error, 1)
	go func() { errCh <- cm.RunWithOptions(ctx, opts) }()
	select {
	case err := <-errCh:
		return err
	case <-time.After(30 * time.Second):
		require.FailNow(t, "Run did not return")
		return nil
	}
}

func TestRunReturnsLeaderElectionErrors(t *testing.T) {
	tests := []struct {
		name        string
		mutate      func(electOpts *LeaderElectionOptions)
		expectedErr string
	}{
		{
			name:        "empty namespace",
			mutate:      func(electOpts *LeaderElectionOptions) { electOpts.LeaderElectionNamespace = "" },
			expectedErr: "Error LeaderElectionNamespace is empty",
		},
		{
			name: "renew deadline that is not shorter than the lease duration",
			mutate: func(electOpts *LeaderElectionOptions) {
				electOpts.LeaderElectionRenewDeadline = electOpts.LeaderElectionLeaseDuration
			},
			expectedErr: "leaseDuration must be greater than renewDeadline",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			cm := f.newManager(t)
			electOpts := NewLeaderElectionOptions()
			tt.mutate(electOpts)

			// The context is never cancelled: Run has to return because of the error.
			err := runManager(t, context.Background(), cm, electOpts)

			assert.ErrorContains(t, err, tt.expectedErr)
			// Run shut down the servers that it started.
			assertShutDown(t, "health", cm.healthzServer.ListenAndServe)
			assertShutDown(t, "metrics", cm.metricsServer.ListenAndServe)
		})
	}
}

func TestRunReturnsErrorWhenCachesDoNotSync(t *testing.T) {
	for _, leaderElect := range []bool{false, true} {
		t.Run(fmt.Sprintf("leaderElect=%v", leaderElect), func(t *testing.T) {
			f := newFixture(t)
			cm := f.newManager(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			// The rollout cache never syncs, and the context is cancelled as soon as the manager
			// waits for it. The manager then takes a while to notice, which is longer than the
			// leader election takes to stop: Run has to wait for the error.
			var waiting sync.Once
			cm.rolloutSynced = func() bool {
				waiting.Do(func() {
					cancel()
					time.Sleep(200 * time.Millisecond)
				})
				return false
			}
			electOpts := NewLeaderElectionOptions()
			electOpts.LeaderElect = leaderElect

			err := runManager(t, ctx, cm, electOpts)

			assert.ErrorContains(t, err, "failed to wait for caches to sync")
			assert.ErrorIs(t, err, context.Canceled)
			assertShutDown(t, "health", cm.healthzServer.ListenAndServe)
			assertShutDown(t, "metrics", cm.metricsServer.ListenAndServe)
		})
	}
}

func TestRunReturnsNilWhenLeaseIsLost(t *testing.T) {
	f := newFixture(t)
	cm := f.newManager(t)
	// The lease cannot be renewed anymore once the caches are synced, which is when the manager
	// starts the controllers.
	var synced atomic.Bool
	f.lock.updateErr = func() error {
		if synced.Load() {
			return errors.New("the lease cannot be renewed")
		}
		return nil
	}
	cm.clusterAnalysisTemplateSynced = func() bool {
		synced.Store(true)
		return true
	}
	electOpts := NewLeaderElectionOptions()
	electOpts.LeaderElectionLeaseDuration = time.Second
	electOpts.LeaderElectionRenewDeadline = 500 * time.Millisecond
	electOpts.LeaderElectionRetryPeriod = 100 * time.Millisecond

	// The context is never cancelled: Run has to return because the lease is lost.
	err := runManager(t, context.Background(), cm, electOpts)

	assert.NoError(t, err)
}

// TestRunTakesTheLeaseOfItsInstance: with leader election, Run asks for the
// lock that is named after the instance ID, in the namespace of the leader
// election, as a holder that is this process and no other, becomes its
// holder, and goes on to start its controllers.
func TestRunTakesTheLeaseOfItsInstance(t *testing.T) {
	// lead runs a Manager until it has the lock and has got as far as starting
	// its controllers, and returns the lock it asked for.
	lead := func() (name, namespace, identity, holder string) {
		f := newFixture(t)
		cm := f.newManager(t)
		cm.instanceID = "my-instance"
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		// The last thing the manager waits for before it starts the controllers. A manager that
		// never gets here never returns, and runManager fails the test.
		cm.clusterAnalysisTemplateSynced = func() bool {
			cancel()
			return true
		}
		electOpts := NewLeaderElectionOptions()
		electOpts.LeaderElectionNamespace = "lease-ns"

		require.NoError(t, runManager(t, ctx, cm, electOpts))

		f.lock.mu.Lock()
		defer f.lock.mu.Unlock()
		require.NotNil(t, f.lock.record, "nobody holds the lock")
		return f.lock.name, f.lock.namespace, f.lock.identity, f.lock.record.HolderIdentity
	}

	name, namespace, identity, holder := lead()
	assert.Equal(t, defaultLeaderElectionLeaseLockName+"-my-instance", name)
	assert.Equal(t, "lease-ns", namespace)
	assert.Equal(t, identity, holder)
	// The identity tells this process from every other: the host, and something of its own.
	hostname, err := os.Hostname()
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(identity, hostname+"_") && len(identity) > len(hostname)+1, "the identity %q does not start with the host name and go on", identity)
	_, _, other, _ := lead()
	assert.NotEqual(t, identity, other, "two managers on one host have the same identity")
}

// TestManagerAsksItsCluster: a Manager from NewManagerFromOptions asks the
// cluster it was given for the two things that the Manager of the fixture
// answers itself. Its lock is a Lease of the name, namespace and holder asked
// for, on the cluster's API; and it takes a cluster that knows Istio's
// resources for one with Istio, and a cluster that does not for one without.
func TestManagerAsksItsCluster(t *testing.T) {
	for _, analysisOnly := range []bool{false, true} {
		t.Run(fmt.Sprintf("analysisOnly=%v", analysisOnly), func(t *testing.T) {
			server := newTestAPIServer(t, "", 0)
			opts := DefaultOptions()
			opts.RESTConfig = &rest.Config{Host: server.URL}
			opts.AnalysisOnly = analysisOnly
			cm, err := NewManagerFromOptions(opts)
			require.NoError(t, err)

			require.NotNil(t, cm.newLeaseLock)
			lock, ok := cm.newLeaseLock("the-lock", "lease-ns", "me").(*resourcelock.LeaseLock)
			require.True(t, ok, "the lock is not a Lease")
			assert.Equal(t, "the-lock", lock.LeaseMeta.Name)
			assert.Equal(t, "lease-ns", lock.LeaseMeta.Namespace)
			assert.Equal(t, "me", lock.Identity())
			assert.Equal(t, cm.kubeClientSet.CoordinationV1(), lock.Client)

			if analysisOnly {
				// The analysis controller on its own has nothing to do with Istio, and never asks:
				// TestRunAnalysisOnly.
				return
			}
			require.NotNil(t, cm.istioExists)
			assert.False(t, cm.istioExists())

			// The same for a cluster that answers a list of VirtualServices.
			withIstio := newTestAPIServer(t, "/virtualservices", http.StatusOK)
			opts = DefaultOptions()
			opts.RESTConfig = &rest.Config{Host: withIstio.URL}
			cm, err = NewManagerFromOptions(opts)
			require.NoError(t, err)
			assert.True(t, cm.istioExists())
		})
	}
}

// startRecord keeps how an informer factory was started: how often, and with
// which stop channel.
type startRecord struct {
	mu    sync.Mutex
	count int
	stop  <-chan struct{}
}

func (r *startRecord) started(stop <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	r.stop = stop
}

// get returns how often the factory was started, and whether the stop channel
// of its last start is closed by now.
func (r *startRecord) get() (count int, stopped bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stop != nil {
		select {
		case <-r.stop:
			stopped = true
		default:
		}
	}
	return r.count, stopped
}

// countingFactory is a factory of dynamic informers that has none and keeps
// how it was started. Anything else that is asked of it panics.
type countingFactory struct {
	dynamicinformer.DynamicSharedInformerFactory
	starts startRecord
}

func (f *countingFactory) Start(stop <-chan struct{}) { f.starts.started(stop) }

// countingKubeFactory is the same for a factory of kube informers.
type countingKubeFactory struct {
	kubeinformers.SharedInformerFactory
	starts startRecord
}

func (f *countingKubeFactory) Start(stop <-chan struct{}) { f.starts.started(stop) }

// TestRunStartsTheIstioInformersOnlyWithIstio: the informers for the
// resources of Istio are started when the cluster has Istio, and left alone
// when it has not: a cluster without Istio does not know the resources.
func TestRunStartsTheIstioInformersOnlyWithIstio(t *testing.T) {
	for _, istio := range []bool{false, true} {
		t.Run(fmt.Sprintf("istio=%v", istio), func(t *testing.T) {
			f := newFixture(t)
			cm := f.newManager(t)
			factory := &countingFactory{}
			cm.istioDynamicInformerFactory = factory
			cm.istioExists = func() bool { return istio }
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			// The last thing the manager waits for before it starts the controllers.
			cm.clusterAnalysisTemplateSynced = func() bool {
				cancel()
				return true
			}
			electOpts := NewLeaderElectionOptions()
			electOpts.LeaderElect = false

			err := runManager(t, ctx, cm, electOpts)

			assert.NoError(t, err)
			want := 0
			if istio {
				want = 1
			}
			count, stopped := factory.starts.get()
			assert.Equal(t, want, count)
			assert.Equal(t, istio, stopped, "the stop channel the informers were started with is the one of the run")
		})
	}
}

// TestRunStartsItsInformersAndRunsUntilItsContextIsDone: without leader
// election, Run starts each informer factory of the Manager once, with a stop
// channel that is closed when Run is over and not before, and does not
// return until its context is done.
func TestRunStartsItsInformersAndRunsUntilItsContextIsDone(t *testing.T) {
	f := newFixture(t)
	cm := f.newManager(t)
	dynamicFactory, clusterFactory := &countingFactory{}, &countingFactory{}
	kube, replicaSets, jobs, configMaps, secrets := &countingKubeFactory{}, &countingKubeFactory{}, &countingKubeFactory{}, &countingKubeFactory{}, &countingKubeFactory{}
	cm.dynamicInformerFactory, cm.clusterDynamicInformerFactory = dynamicFactory, clusterFactory
	cm.kubeInformerFactory, cm.replicaSetInformerFactory, cm.jobInformerFactory = kube, replicaSets, jobs
	cm.notificationConfigMapInformerFactory, cm.notificationSecretInformerFactory = configMaps, secrets
	started := map[string]*startRecord{
		"dynamic": &dynamicFactory.starts, "cluster dynamic": &clusterFactory.starts,
		"kube": &kube.starts, "ReplicaSet": &replicaSets.starts, "Job": &jobs.starts,
		"notification ConfigMap": &configMaps.starts, "notification Secret": &secrets.starts,
	}
	// The last thing the manager waits for before it starts the controllers.
	leading := make(chan struct{})
	var once sync.Once
	cm.clusterAnalysisTemplateSynced = func() bool {
		once.Do(func() { close(leading) })
		return true
	}
	electOpts := NewLeaderElectionOptions()
	electOpts.LeaderElect = false
	opts := DefaultOptions()
	opts.LeaderElection = *electOpts
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- cm.RunWithOptions(ctx, opts) }()

	select {
	case <-leading:
	case err := <-done:
		require.FailNow(t, "Run returned before it started its controllers", "%v", err)
	case <-time.After(30 * time.Second):
		require.FailNow(t, "the manager did not start")
	}
	// Run has nothing left to do but to wait for its context. A Run that returns on its own has
	// returned long before half a second is over.
	select {
	case err := <-done:
		require.FailNow(t, "Run returned before its context was done", "%v", err)
	case <-time.After(500 * time.Millisecond):
	}
	for name, record := range started {
		count, stopped := record.get()
		assert.Equal(t, 1, count, "starts of the %s informer factory", name)
		assert.False(t, stopped, "the %s informers were stopped while the manager runs", name)
	}

	cancel()
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(30 * time.Second):
		require.FailNow(t, "Run did not return")
	}
	for name, record := range started {
		_, stopped := record.get()
		assert.True(t, stopped, "the %s informers were started with a stop channel that outlives the run", name)
	}
}

// TestRunAnalysisOnly: a Manager that runs the analysis controller alone has
// no other controller, no queue but the one of AnalysisRuns and no answer to
// whether the cluster has Istio, and needs none of them: it leads, leaves the
// informers of the notifications and of Istio alone, and stops when its
// context is done.
func TestRunAnalysisOnly(t *testing.T) {
	f := newFixture(t)
	cm := f.newManager(t)
	// What the constructor of an analysis-only Manager leaves out. Using any of it panics.
	cm.onlyAnalysisMode = true
	cm.rolloutController, cm.serviceController, cm.ingressController, cm.experimentController = nil, nil, nil, nil
	cm.notificationsController = nil
	cm.rolloutWorkqueue, cm.serviceWorkqueue, cm.ingressWorkqueue, cm.experimentWorkqueue = nil, nil, nil, nil
	cm.istioExists = nil
	istio, configMaps, secrets := &countingFactory{}, &countingKubeFactory{}, &countingKubeFactory{}
	cm.istioDynamicInformerFactory = istio
	cm.notificationConfigMapInformerFactory, cm.notificationSecretInformerFactory = configMaps, secrets
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The last thing the manager waits for before it starts the analysis controller. The
	// controller is given a moment to be started before the run is ended.
	var once sync.Once
	cm.clusterAnalysisTemplateSynced = func() bool {
		once.Do(func() { time.AfterFunc(100*time.Millisecond, cancel) })
		return true
	}
	electOpts := NewLeaderElectionOptions()
	electOpts.LeaderElect = false

	err := runManager(t, ctx, cm, electOpts)

	assert.NoError(t, err)
	for name, record := range map[string]*startRecord{"Istio": &istio.starts, "notification ConfigMap": &configMaps.starts, "notification Secret": &secrets.starts} {
		count, _ := record.get()
		assert.Equal(t, 0, count, "starts of the %s informer factory", name)
	}
}
