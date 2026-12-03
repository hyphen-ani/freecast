package brand

const (
	APIGroup         = APIGroupShort + "." + Domain
	ControllerName   = Name + "-controller"
	FieldManager     = Name
	LeaderElectionID = Name + "-leader." + Domain
	MetricsNamespace = Name
	Finalizer        = Domain + "/finalizer"
)

func Annotation(key string) string {
	return Domain + "/" + key
}

var (
	// AnnotationPaused stops all automation for a workload or namespace.
	AnnotationPaused = Annotation("paused")
	// AnnotationDoNotEvict protects a pod from consolidation.
	AnnotationDoNotEvict = Annotation("do-not-evict")
)
