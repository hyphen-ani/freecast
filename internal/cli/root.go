package cli

import (
	"context"
	"fmt"
	"sort"

	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
	"github.com/hyphen-ani/freecast/internal/brand"
)

// Version is set at build time with -ldflags "-X <module>/internal/cli.Version=v0.1.0".
var Version = "dev"

type globalOptions struct {
	kubeconfig    string
	kubeContext   string
	namespace     string
	allNamespaces bool
}

// NewRootCommand builds the command tree.
func NewRootCommand() *cobra.Command {
	opts := &globalOptions{}
	if Version == "" {
		Version = "dev"
	}
	root := &cobra.Command{
		Use:           brand.CLIName,
		Short:         brand.DisplayName + " command line: see what your workloads really need",
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	f := root.PersistentFlags()
	f.StringVar(&opts.kubeconfig, "kubeconfig", "", "Path to the kubeconfig file (default: $KUBECONFIG or ~/.kube/config)")
	f.StringVar(&opts.kubeContext, "context", "", "Kubeconfig context to use")
	f.StringVarP(&opts.namespace, "namespace", "n", "", "Namespace (default: the context's namespace)")
	f.BoolVarP(&opts.allNamespaces, "all-namespaces", "A", false, "Use every namespace")

	root.AddCommand(newStatusCommand(opts), newSimulateCommand(opts), newReportCommand(opts))
	return root
}

// session is a connected client and the namespace to work in.
type session struct {
	client    client.Client
	namespace string // "" means all namespaces
}

func (o *globalOptions) connect() (*session, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if o.kubeconfig != "" {
		rules.ExplicitPath = o.kubeconfig
	}
	cc := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules,
		&clientcmd.ConfigOverrides{CurrentContext: o.kubeContext})

	cfg, err := cc.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig: %w", err)
	}
	scheme := runtime.NewScheme()
	if err := autoscalingv1alpha1.AddToScheme(scheme); err != nil {
		return nil, err
	}
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return nil, fmt.Errorf("create client: %w", err)
	}

	ns := ""
	if !o.allNamespaces {
		ns = o.namespace
		if ns == "" {
			if ns, _, err = cc.Namespace(); err != nil {
				return nil, err
			}
		}
	}
	return &session{client: c, namespace: ns}, nil
}

func (s *session) scope() string {
	if s.namespace == "" {
		return "all namespaces"
	}
	return "namespace " + s.namespace
}

func (s *session) listOptions() []client.ListOption {
	if s.namespace == "" {
		return nil
	}
	return []client.ListOption{client.InNamespace(s.namespace)}
}

// policies returns CastPolicies sorted by namespace and name.
func (s *session) policies(ctx context.Context) ([]autoscalingv1alpha1.CastPolicy, error) {
	var list autoscalingv1alpha1.CastPolicyList
	if err := s.client.List(ctx, &list, s.listOptions()...); err != nil {
		return nil, friendly(err)
	}
	items := list.Items
	sort.Slice(items, func(i, j int) bool {
		if items[i].Namespace != items[j].Namespace {
			return items[i].Namespace < items[j].Namespace
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

func (s *session) events(ctx context.Context) ([]autoscalingv1alpha1.CastEvent, error) {
	var list autoscalingv1alpha1.CastEventList
	if err := s.client.List(ctx, &list, s.listOptions()...); err != nil {
		return nil, friendly(err)
	}
	return list.Items, nil
}

// friendly turns "no matches for kind" into advice.
func friendly(err error) error {
	if meta.IsNoMatchError(err) {
		return fmt.Errorf("%s is not installed in this cluster: its CRDs are missing (run make install)", brand.DisplayName)
	}
	return err
}
