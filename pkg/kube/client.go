package kube

import (
	"context"
	"fmt"
	"os"
	goruntime "runtime"
	"strconv"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/version"
	"github.com/go-logr/logr"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	toolscache "k8s.io/client-go/tools/cache"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"
	gatewayv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"

	metricsv1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
	metricsclient "k8s.io/metrics/pkg/client/clientset/versioned"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrllog "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

var runtimeScheme = runtime.NewScheme()

const (
	defaultCacheSyncTimeout = 60 * time.Second
	defaultKubeAPIQPS       = 50
	defaultKubeAPIBurst     = 100
	kubectlLastAppliedAnno  = "kubectl.kubernetes.io/last-applied-configuration"
)

// cacheSyncTimeout returns the configured cache sync timeout, overridable via
// the KUBE_OSPREY_CACHE_SYNC_TIMEOUT env var (in seconds). The initial LIST for
// informers on large/remote clusters can take a long time, so the default is
// generous and remains configurable for edge cases.
func cacheSyncTimeout() time.Duration {
	if v := common.Getenv("CACHE_SYNC_TIMEOUT"); v != "" {
		if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return defaultCacheSyncTimeout
}

// kubeAPIQPS returns the QPS limit for the Kubernetes API client, overridable
// via the KUBE_OSPREY_KUBE_API_QPS env var. Defaults to 50 (client-go default is 5,
// which is too low for large/remote clusters during the initial cache sync).
func kubeAPIQPS() float32 {
	if v := common.Getenv("KUBE_API_QPS"); v != "" {
		if qps, err := strconv.ParseFloat(v, 32); err == nil && qps > 0 {
			return float32(qps)
		}
	}
	return defaultKubeAPIQPS
}

// kubeAPIBurst returns the burst limit for the Kubernetes API client,
// overridable via the KUBE_OSPREY_KUBE_API_BURST env var. Defaults to 100 (client-go
// default is 10).
func kubeAPIBurst() int {
	if v := common.Getenv("KUBE_API_BURST"); v != "" {
		if burst, err := strconv.Atoi(v); err == nil && burst > 0 {
			return burst
		}
	}
	return defaultKubeAPIBurst
}

func init() {
	ctrllog.SetLogger(controllerRuntimeLogger(klog.NewKlogr()))
	_ = scheme.AddToScheme(runtimeScheme)
	_ = apiextensionsv1.AddToScheme(runtimeScheme)
	_ = gatewayv1.AddToScheme(runtimeScheme)
	_ = gatewayv1alpha2.AddToScheme(runtimeScheme)
	_ = gatewayv1beta1.AddToScheme(runtimeScheme)
	_ = metricsv1.AddToScheme(runtimeScheme)
}

func controllerRuntimeLogger(logger logr.Logger) logr.Logger {
	return logr.New(controllerRuntimeLogSink{sink: logger.GetSink()})
}

type controllerRuntimeLogSink struct {
	sink logr.LogSink
}

func (l controllerRuntimeLogSink) Init(info logr.RuntimeInfo) {
	l.sink.Init(info)
}

func (l controllerRuntimeLogSink) Enabled(level int) bool {
	return klog.V(2).Enabled() && l.sink.Enabled(level)
}

func (l controllerRuntimeLogSink) Info(level int, msg string, keysAndValues ...any) {
	if !klog.V(2).Enabled() {
		return
	}
	l.sink.Info(level, msg, keysAndValues...)
}

func (l controllerRuntimeLogSink) Error(err error, msg string, keysAndValues ...any) {
	if !klog.V(2).Enabled() {
		return
	}
	l.sink.Error(err, msg, keysAndValues...)
}

func (l controllerRuntimeLogSink) WithValues(keysAndValues ...any) logr.LogSink {
	l.sink = l.sink.WithValues(keysAndValues...)
	return l
}

func (l controllerRuntimeLogSink) WithName(name string) logr.LogSink {
	l.sink = l.sink.WithName(name)
	return l
}

func (l controllerRuntimeLogSink) WithCallDepth(depth int) logr.LogSink {
	if sink, ok := l.sink.(logr.CallDepthLogSink); ok {
		l.sink = sink.WithCallDepth(depth)
	}
	return l
}

// K8sClient holds the Kubernetes client instances
type K8sClient struct {
	client.Client
	APIReader     client.Reader
	ClientSet     kubernetes.Interface
	Configuration *rest.Config
	MetricsClient *metricsclient.Clientset
	CacheEnabled  bool // true when using controller-runtime informer cache

	cancel context.CancelFunc
}

// DirectReader returns an uncached reader when available so callers that need
// full objects stripped from the informer cache can bypass it.
func (c *K8sClient) DirectReader() client.Reader {
	if c.APIReader != nil {
		return c.APIReader
	}
	return c.Client
}

// NewClient creates a K8sClient from a rest.Config
func NewClient(config *rest.Config) (*K8sClient, error) {
	config.UserAgent = fmt.Sprintf("kube-osprey/%s (%s/%s)", version.Version, goruntime.GOOS, goruntime.GOARCH)

	// Tune QPS/Burst so the initial cache sync LIST on large/remote clusters is
	// not throttled by the client-go defaults (QPS=5, Burst=10). Values are
	// overridable via KUBE_OSPREY_KUBE_API_QPS and KUBE_OSPREY_KUBE_API_BURST. A value
	// explicitly set on the rest.Config (e.g. from kubeconfig) is preserved.
	if config.QPS == 0 {
		config.QPS = kubeAPIQPS()
	}
	if config.Burst == 0 {
		config.Burst = kubeAPIBurst()
	}

	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, err
	}

	metricsClient, err := metricsclient.NewForConfig(config)
	if err != nil {
		klog.Warningf("failed to create metrics client: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cacheEnabled := os.Getenv("DISABLE_CACHE") != "true"

	var c client.Client
	var apiReader client.Reader
	if !cacheEnabled {
		c, err = client.New(config, client.Options{
			Scheme: runtimeScheme,
		})
		if err != nil {
			cancel()
			return nil, fmt.Errorf("failed to create client: %w", err)
		}
		apiReader = c
	} else {
		stripManagedFields := cache.TransformStripManagedFields()
		mgr, err := manager.New(config, manager.Options{
			Scheme:         runtimeScheme,
			LeaderElection: false,
			Metrics: metricsserver.Options{
				BindAddress: "0", // Disable metrics server
			},
			Cache: cache.Options{
				DefaultTransform: stripManagedFields,
				ByObject: map[client.Object]cache.ByObject{
					&apiextensionsv1.CustomResourceDefinition{}: {
						Transform: func(obj any) (any, error) {
							obj, err := stripManagedFields(obj)
							if err != nil {
								return obj, err
							}
							if crd, ok := obj.(*apiextensionsv1.CustomResourceDefinition); ok {
								// CRD openAPIV3Schema blocks dominate cache memory and are
								// not rendered by the UI.
								delete(crd.Annotations, kubectlLastAppliedAnno)
								for i := range crd.Spec.Versions {
									crd.Spec.Versions[i].Schema = nil
								}
							}
							return obj, nil
						},
					},
					&corev1.Secret{}: {
						Transform: func(obj any) (any, error) {
							obj, err := stripManagedFields(obj)
							if err != nil {
								return obj, err
							}
							if secret, ok := obj.(*corev1.Secret); ok {
								// Secret payloads are only shown on the detail page, which
								// reads them straight from the API server.
								delete(secret.Annotations, kubectlLastAppliedAnno)
								for k := range secret.Data {
									secret.Data[k] = nil
								}
							}
							return obj, nil
						},
					},
				},
				DefaultWatchErrorHandler: func(ctx context.Context, r *toolscache.Reflector, err error) {
				},
			},
		})
		if err != nil {
			cancel()
			return nil, err
		}

		// Add field indexer for Pod spec.nodeName to enable efficient querying by node
		if err := mgr.GetFieldIndexer().IndexField(ctx, &corev1.Pod{}, "spec.nodeName", func(rawObj client.Object) []string {
			pod := rawObj.(*corev1.Pod)
			if pod.Spec.NodeName == "" {
				return nil
			}
			return []string{pod.Spec.NodeName}
		}); err != nil {
			cancel()
			return nil, fmt.Errorf("failed to create field indexer for spec.nodeName: %w", err)
		}
		go func() {
			if err := mgr.Start(ctx); err != nil {
				fmt.Printf("Error starting manager: %v\n", err)
			}
		}()
		syncCtx, syncCancel := context.WithTimeout(ctx, cacheSyncTimeout())
		defer syncCancel()
		if !mgr.GetCache().WaitForCacheSync(syncCtx) {
			cancel()
			return nil, fmt.Errorf("failed to wait for cache sync (timeout: %s); "+
				"the cluster may be too large or the API server too slow. "+
				"Consider increasing KUBE_OSPREY_CACHE_SYNC_TIMEOUT or setting DISABLE_CACHE=true", cacheSyncTimeout())
		}
		c = mgr.GetClient()
	}

	return &K8sClient{
		Client:        c,
		APIReader:     apiReader,
		ClientSet:     clientset,
		Configuration: config,
		MetricsClient: metricsClient,
		CacheEnabled:  cacheEnabled,
		cancel:        cancel,
	}, nil
}

// prewarmLists construct the high-traffic list types whose informers are
// started on connect so that the first page views do not trigger concurrent
// full LISTs.
var prewarmLists = []func() client.ObjectList{
	func() client.ObjectList { return &corev1.PodList{} },
	func() client.ObjectList { return &appsv1.DeploymentList{} },
	func() client.ObjectList { return &appsv1.StatefulSetList{} },
	func() client.ObjectList { return &appsv1.DaemonSetList{} },
	func() client.ObjectList { return &corev1.ServiceList{} },
	func() client.ObjectList { return &corev1.ConfigMapList{} },
	func() client.ObjectList { return &networkingv1.IngressList{} },
	func() client.ObjectList { return &gatewayv1.GatewayList{} },
	func() client.ObjectList { return &gatewayv1.HTTPRouteList{} },
	func() client.ObjectList { return &corev1.NamespaceList{} },
	func() client.ObjectList { return &corev1.NodeList{} },
}

// PrewarmInformerCache eagerly starts the informer for common resource types,
// one at a time with a pause between each, so the initial LIST requests are
// staggered instead of arriving as a burst. Failures are expected for types
// the cluster does not serve (e.g. Ingress without a networking backend) and
// only logged.
func (c *K8sClient) PrewarmInformerCache(ctx context.Context) {
	if !c.CacheEnabled {
		return
	}
	for _, newList := range prewarmLists {
		select {
		case <-ctx.Done():
			return
		default:
		}
		list := newList()
		if err := c.List(ctx, list); err != nil {
			klog.V(2).Infof("prewarm %T skipped: %v", list, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (c *K8sClient) Stop(name string) {
	klog.Infof("Stopping K8s client for %s", name)
	c.cancel()
}

// GetScheme returns the runtime scheme used by the client
func GetScheme() *runtime.Scheme {
	return runtimeScheme
}

func WaitForResourceDeletion(ctx context.Context, client client.Client, obj client.Object, timeout time.Duration) error {
	uid := obj.GetUID()
	key := types.NamespacedName{
		Namespace: obj.GetNamespace(),
		Name:      obj.GetName(),
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	timeoutCh := time.After(timeout)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timeoutCh:
			return fmt.Errorf("timed out waiting for resource deletion: %s", key)
		case <-ticker.C:
			if err := client.Get(ctx, key, obj); err != nil {
				if errors.IsNotFound(err) {
					return nil
				}
				return fmt.Errorf("failed to get resource: %w", err)
			} else if obj.GetUID() != uid {
				// A replacement with the same name means the original was deleted.
				return nil
			}
		}
	}
}
