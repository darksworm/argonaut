package neat

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"gopkg.in/yaml.v3"
)

type p10Result struct {
	Out   string
	Err   string
	Panic string
}

type p10Case struct {
	fn     func(string) (string, error)
	fnName string
	name   string
	in     string
	want   p10Result
}

func p10Call(fn func(string) (string, error), in string) (res p10Result) {
	defer func() {
		if r := recover(); r != nil {
			res.Panic = fmt.Sprint(r)
		}
	}()
	out, err := fn(in)
	res.Out = out
	if err != nil {
		res.Err = err.Error()
	}
	return res
}

var p10Cases = []p10Case{
	{Neat, "Neat", "empty", "", p10Result{Err: "error in neat, input json is empty"}},
	{Neat, "Neat", "short invalid json panics", "{", p10Result{Panic: "runtime error: slice bounds out of range [:20] with length 1"}},
	{Neat, "Neat", "long invalid json", "{\"kind\": \"Pod\", \"metadata\": {\"name\": broken}}", p10Result{Out: "{\"kind\": \"Pod\", \"metadata\": {\"name\": broken}}", Err: "error in neat, input is not a valid json: {\"kind\": \"Pod\", \"met"}},
	{Neat, "Neat", "scalar number", "5", p10Result{Out: "{}"}},
	{Neat, "Neat", "scalar string", "\"abc\"", p10Result{Out: "{}"}},
	{Neat, "Neat", "top-level array", "[1,2]", p10Result{Out: "[1,2]", Err: "error in neatMetadata : error setting new metadata : cannot set array element for non-numeric key 'metadata'"}},
	{Neat, "Neat", "empty object", "{}", p10Result{Out: "{}"}},
	{Neat, "Neat", "list of mixed items", "{\"apiVersion\":\"v1\",\"kind\":\"List\",\"metadata\":{\"name\":\"l\",\"uid\":\"u\",\"annotations\":{\"kubectl.kubernetes.io/last-applied-configuration\":\"{}\",\"keep\":\"me\"}},\"items\":[{\"kind\":\"Pod\",\"metadata\":{\"name\":\"p\",\"uid\":\"1\"},\"spec\":{\"nodeName\":\"n1\",\"serviceAccount\":\"sa\",\"restartPolicy\":\"Always\"},\"status\":{\"phase\":\"Running\"}},\"\",5,\"a string item that is long enough\",{\"kind\":\"Service\",\"spec\":{\"type\":\"ClusterIP\",\"clusterIP\":\"10.0.0.1\",\"ports\":[{\"port\":80,\"protocol\":\"TCP\"}]}},{\"kind\":\"List\",\"items\":[{\"kind\":\"ConfigMap\",\"data\":{},\"metadata\":{\"name\":\"cm\"}}]}],\"status\":{\"x\":1},\"extra\":{}}", p10Result{Out: "{\"apiVersion\":\"v1\",\"kind\":\"List\",\"metadata\":{\"annotations\":{\"keep\":\"me\"},\"name\":\"l\"},\"items\":[{\"kind\":\"Pod\",\"metadata\":{\"name\":\"p\"}},\"\",{},\"a string item that is long enough\",{\"kind\":\"Service\",\"spec\":{\"ports\":[{\"port\":80}]}},{\"kind\":\"List\",\"items\":[{\"kind\":\"ConfigMap\",\"metadata\":{\"name\":\"cm\"}}],\"metadata\":{}}],\"status\":{\"x\":1},\"extra\":{}}"}},
	{Neat, "Neat", "list with short string item panics", "{\"kind\":\"List\",\"items\":[\"hello\"]}", p10Result{Panic: "runtime error: slice bounds out of range [:20] with length 5"}},
	{Neat, "Neat", "list with empty items", "{\"kind\":\"List\",\"items\":[],\"metadata\":{\"resourceVersion\":\"1\"}}", p10Result{Out: "{\"kind\":\"List\",\"items\":[],\"metadata\":{}}"}},
	{Neat, "Neat", "pod with default-token volumes and mounts", "{\"apiVersion\":\"v1\",\"kind\":\"Pod\",\"metadata\":{\"name\":\"p\",\"namespace\":\"ns\",\"uid\":\"u\",\"creationTimestamp\":\"t\",\"labels\":{\"app\":\"a\"},\"annotations\":{\"kubectl.kubernetes.io/last-applied-configuration\":\"{}\",\"note\":\"keep\"}},\"spec\":{\"nodeName\":\"node-1\",\"serviceAccount\":\"sa\",\"serviceAccountName\":\"sa\",\"restartPolicy\":\"Always\",\"dnsPolicy\":\"ClusterFirst\",\"terminationGracePeriodSeconds\":30,\"volumes\":[{\"name\":\"default-token-a\",\"secret\":{}},{\"name\":\"default-token-b\"},{\"name\":\"data\",\"emptyDir\":{}},{\"name\":\"default-token-c\"}],\"containers\":[{\"name\":\"c1\",\"image\":\"nginx\",\"imagePullPolicy\":\"IfNotPresent\",\"terminationMessagePath\":\"/dev/termination-log\",\"terminationMessagePolicy\":\"File\",\"volumeMounts\":[{\"name\":\"default-token-a\",\"mountPath\":\"/a\"},{\"name\":\"data\",\"mountPath\":\"/d\"},{\"name\":\"default-token-b\",\"mountPath\":\"/b\"}],\"env\":[],\"args\":[\"\"]},{\"name\":\"c2\",\"image\":\"busybox\",\"imagePullPolicy\":\"Always\",\"volumeMounts\":[{\"name\":\"default-token-x\"}]}]},\"status\":{\"phase\":\"Running\"}}", p10Result{Out: "{\"apiVersion\":\"v1\",\"kind\":\"Pod\",\"metadata\":{\"annotations\":{\"note\":\"keep\"},\"labels\":{\"app\":\"a\"},\"name\":\"p\",\"namespace\":\"ns\"},\"spec\":{\"serviceAccountName\":\"sa\",\"volumes\":[{\"name\":\"default-token-b\"},{\"name\":\"default-token-c\"}],\"containers\":[{\"args\":[\"\"],\"image\":\"nginx\",\"name\":\"c1\",\"volumeMounts\":[{\"mountPath\":\"/d\",\"name\":\"data\"},{\"mountPath\":\"/b\",\"name\":\"default-token-b\"}]},{\"image\":\"busybox\",\"name\":\"c2\"}]}}"}},
	{Neat, "Neat", "pod with two adjacent default-token volumes", "{\"kind\":\"Pod\",\"spec\":{\"volumes\":[{\"name\":\"default-token-a\"},{\"name\":\"default-token-b\"},{\"name\":\"keep\"}],\"containers\":[{\"name\":\"c\",\"volumeMounts\":[{\"name\":\"default-token-a\"},{\"name\":\"default-token-b\"},{\"name\":\"keep\"}]}],\"serviceAccount\":\"x\",\"serviceAccountName\":\"x\"}}", p10Result{Out: "{\"kind\":\"Pod\",\"spec\":{\"volumes\":[{\"name\":\"default-token-b\"}],\"containers\":[{\"name\":\"c\",\"volumeMounts\":[{\"name\":\"default-token-b\"}]}],\"serviceAccountName\":\"x\"}}"}},
	{Neat, "Neat", "pod with non-default values", "{\"kind\":\"Pod\",\"metadata\":{\"name\":\"p\"},\"spec\":{\"restartPolicy\":\"Never\",\"dnsPolicy\":\"Default\",\"terminationGracePeriodSeconds\":60,\"containers\":[{\"name\":\"c\",\"imagePullPolicy\":\"Never\",\"terminationMessagePath\":\"/tmp/log\",\"terminationMessagePolicy\":\"FallbackToLogsOnError\"}]}}", p10Result{Out: "{\"kind\":\"Pod\",\"metadata\":{\"name\":\"p\"},\"spec\":{\"restartPolicy\":\"Never\",\"dnsPolicy\":\"Default\",\"terminationGracePeriodSeconds\":60,\"containers\":[{\"imagePullPolicy\":\"Never\",\"name\":\"c\",\"terminationMessagePath\":\"/tmp/log\",\"terminationMessagePolicy\":\"FallbackToLogsOnError\"}]}}"}},
	{Neat, "Neat", "pod with non-object containers", "{\"kind\":\"Pod\",\"spec\":{\"containers\":[\"notanobject\",5,{\"name\":\"c\",\"imagePullPolicy\":\"Always\"}]}}", p10Result{Out: "{\"kind\":\"Pod\",\"spec\":{\"containers\":[\"notanobject\",5,{\"name\":\"c\"}]}}"}},
	{Neat, "Neat", "non-pod kind keeps default-token volumes", "{\"kind\":\"ReplicaSet\",\"spec\":{\"nodeName\":\"n\",\"serviceAccount\":\"sa\",\"volumes\":[{\"name\":\"default-token-a\"}],\"template\":{\"spec\":{\"restartPolicy\":\"Always\",\"containers\":[{\"name\":\"c\",\"terminationMessagePolicy\":\"File\"}]}}}}", p10Result{Out: "{\"kind\":\"ReplicaSet\",\"spec\":{\"serviceAccount\":\"sa\",\"volumes\":[{\"name\":\"default-token-a\"}],\"template\":{\"spec\":{\"containers\":[{\"name\":\"c\"}]}}}}"}},
	{Neat, "Neat", "service with cluster defaults", "{\"apiVersion\":\"v1\",\"kind\":\"Service\",\"metadata\":{\"name\":\"s\",\"namespace\":\"ns\",\"resourceVersion\":\"1\"},\"spec\":{\"clusterIP\":\"10.43.211.195\",\"clusterIPs\":[\"10.43.211.195\"],\"internalTrafficPolicy\":\"Cluster\",\"ipFamilies\":[\"IPv4\"],\"ipFamilyPolicy\":\"SingleStack\",\"ports\":[{\"name\":\"http\",\"port\":80,\"protocol\":\"TCP\",\"targetPort\":8080},{\"name\":\"dns\",\"port\":53,\"protocol\":\"UDP\"},{\"port\":81}],\"selector\":{\"app\":\"a\"},\"sessionAffinity\":\"None\",\"type\":\"ClusterIP\"},\"status\":{\"loadBalancer\":{}}}", p10Result{Out: "{\"apiVersion\":\"v1\",\"kind\":\"Service\",\"metadata\":{\"name\":\"s\",\"namespace\":\"ns\"},\"spec\":{\"ports\":[{\"name\":\"http\",\"port\":80,\"targetPort\":8080},{\"name\":\"dns\",\"port\":53,\"protocol\":\"UDP\"},{\"port\":81}],\"selector\":{\"app\":\"a\"}}}"}},
	{Neat, "Neat", "service with non-default values", "{\"kind\":\"Service\",\"spec\":{\"type\":\"NodePort\",\"sessionAffinity\":\"ClientIP\",\"internalTrafficPolicy\":\"Local\",\"ipFamilyPolicy\":\"PreferDualStack\",\"ipFamilies\":[\"IPv4\",\"IPv6\"],\"ports\":[]}}", p10Result{Out: "{\"kind\":\"Service\",\"spec\":{\"type\":\"NodePort\",\"sessionAffinity\":\"ClientIP\",\"internalTrafficPolicy\":\"Local\",\"ipFamilyPolicy\":\"PreferDualStack\",\"ipFamilies\":[\"IPv4\",\"IPv6\"]}}"}},
	{Neat, "Neat", "service with odd shapes", "{\"kind\":\"Service\",\"spec\":{\"ipFamilies\":\"IPv4\",\"ports\":{\"port\":80,\"protocol\":\"TCP\"},\"clusterIP\":\"None\"}}", p10Result{Out: "{\"kind\":\"Service\",\"spec\":{\"ipFamilies\":\"IPv4\",\"ports\":{\"port\":80,\"protocol\":\"TCP\"}}}"}},
	{Neat, "Neat", "service with ipv6 family and no spec ports", "{\"kind\":\"Service\",\"spec\":{\"ipFamilies\":[\"IPv6\"],\"type\":\"LoadBalancer\"}}", p10Result{Out: "{\"kind\":\"Service\",\"spec\":{\"ipFamilies\":[\"IPv6\"],\"type\":\"LoadBalancer\"}}"}},
	{Neat, "Neat", "deployment with defaults", "{\"apiVersion\":\"apps/v1\",\"kind\":\"Deployment\",\"metadata\":{\"name\":\"d\",\"generation\":3,\"annotations\":{\"deployment.kubernetes.io/revision\":\"1\"}},\"spec\":{\"replicas\":3,\"progressDeadlineSeconds\":600,\"revisionHistoryLimit\":10,\"strategy\":{\"type\":\"RollingUpdate\",\"rollingUpdate\":{\"maxSurge\":\"25%\"}},\"selector\":{\"matchLabels\":{\"app\":\"a\"}},\"template\":{\"metadata\":{\"labels\":{\"app\":\"a\"},\"creationTimestamp\":null},\"spec\":{\"nodeName\":\"n\",\"restartPolicy\":\"Always\",\"dnsPolicy\":\"ClusterFirst\",\"terminationGracePeriodSeconds\":30,\"schedulerName\":\"default-scheduler\",\"securityContext\":{},\"containers\":[{\"name\":\"c\",\"image\":\"nginx:latest\",\"imagePullPolicy\":\"IfNotPresent\",\"terminationMessagePath\":\"/dev/termination-log\",\"terminationMessagePolicy\":\"File\",\"resources\":{},\"ports\":[{\"containerPort\":80,\"protocol\":\"TCP\"}]}]}}},\"status\":{\"replicas\":3}}", p10Result{Out: "{\"apiVersion\":\"apps/v1\",\"kind\":\"Deployment\",\"metadata\":{\"annotations\":{\"deployment.kubernetes.io/revision\":\"1\"},\"name\":\"d\"},\"spec\":{\"replicas\":3,\"strategy\":{\"rollingUpdate\":{\"maxSurge\":\"25%\"}},\"selector\":{\"matchLabels\":{\"app\":\"a\"}},\"template\":{\"metadata\":{\"labels\":{\"app\":\"a\"},\"creationTimestamp\":null},\"spec\":{\"nodeName\":\"n\",\"schedulerName\":\"default-scheduler\",\"containers\":[{\"image\":\"nginx:latest\",\"name\":\"c\",\"ports\":[{\"containerPort\":80,\"protocol\":\"TCP\"}]}]}}}}"}},
	{Neat, "Neat", "deployment with non-default values", "{\"kind\":\"Deployment\",\"spec\":{\"progressDeadlineSeconds\":300,\"revisionHistoryLimit\":3,\"strategy\":{\"type\":\"Recreate\"},\"template\":{\"spec\":{\"restartPolicy\":\"OnFailure\",\"terminationGracePeriodSeconds\":\"30\",\"containers\":[]}}}}", p10Result{Out: "{\"kind\":\"Deployment\",\"spec\":{\"progressDeadlineSeconds\":300,\"revisionHistoryLimit\":3,\"strategy\":{\"type\":\"Recreate\"},\"template\":{\"spec\":{\"restartPolicy\":\"OnFailure\",\"terminationGracePeriodSeconds\":\"30\"}}}}"}},
	{Neat, "Neat", "deployment without template", "{\"kind\":\"Deployment\",\"spec\":{\"progressDeadlineSeconds\":600,\"strategy\":{\"type\":\"RollingUpdate\"},\"restartPolicy\":\"Always\",\"containers\":[{\"name\":\"c\",\"imagePullPolicy\":\"Always\"}]}}", p10Result{Out: "{\"kind\":\"Deployment\",\"spec\":{\"containers\":[{\"name\":\"c\"}]}}"}},
	{Neat, "Neat", "nested and odd empty keys", "{\"kind\":\"Thing\",\"spec\":{\"a\":{\"b\":{\"c\":[]}},\"list\":[{},{\"x\":\"\"},[]],\"a.b\":{},\"w*\":[],\"keep\":\"\",\"zero\":0,\"null\":null,\"f\":false},\"data\":{\"x\":[{}]}}", p10Result{Out: "{\"kind\":\"Thing\",\"spec\":{\"list\":[{\"x\":\"\"},[]],\"a.b\":{},\"w*\":[],\"keep\":\"\",\"zero\":0,\"null\":null,\"f\":false}}"}},
	{Neat, "Neat", "metadata with only clutter", "{\"kind\":\"ConfigMap\",\"metadata\":{\"uid\":\"u\",\"resourceVersion\":\"2\"},\"data\":{\"k\":\"v\"}}", p10Result{Out: "{\"kind\":\"ConfigMap\",\"data\":{\"k\":\"v\"}}"}},
	{Clean, "Clean", "empty", "", p10Result{}},
	{Clean, "Clean", "whitespace only", "  \n\t ", p10Result{}},
	{Clean, "Clean", "short invalid json panics", "{", p10Result{Panic: "runtime error: slice bounds out of range [:20] with length 1"}},
	{Clean, "Clean", "long invalid json", "{\"kind\": \"Pod\", \"metadata\": {\"name\": broken}}", p10Result{Out: "{\"kind\": \"Pod\", \"metadata\": {\"name\": broken}}", Err: "error in neat, input is not a valid json: {\"kind\": \"Pod\", \"met"}},
	{Clean, "Clean", "json with leading whitespace", "  {\"kind\":\"Service\",\"metadata\":{\"name\":\"s\",\"uid\":\"u\"},\"spec\":{\"type\":\"ClusterIP\",\"ports\":[{\"port\":80,\"protocol\":\"TCP\"}]},\"status\":{}}", p10Result{Out: "  {\"kind\":\"Service\",\"metadata\":{\"name\":\"s\"},\"spec\":{\"ports\":[{\"port\":80}]}}"}},
	{Clean, "Clean", "json array", "[1,2]", p10Result{Out: "[1,2]", Err: "error in neatMetadata : error setting new metadata : cannot set array element for non-numeric key 'metadata'"}},
	{Clean, "Clean", "invalid yaml", "a: [", p10Result{Out: "a: [", Err: "failed to parse YAML: yaml: line 1: did not find expected node content"}},
	{Clean, "Clean", "yaml with infinity", "kind: Pod\nspec:\n  x: .inf\n", p10Result{Out: "kind: Pod\nspec:\n  x: .inf\n", Err: "failed to convert to JSON: json: unsupported value: +Inf"}},
	{Clean, "Clean", "yaml sequence", "- 1\n- 2", p10Result{Out: "- 1\n- 2", Err: "error in neatMetadata : error setting new metadata : cannot set array element for non-numeric key 'metadata'"}},
	{Clean, "Clean", "yaml scalar", "5", p10Result{Out: "{}\n"}},
	{Clean, "Clean", "yaml non-string key", "abc: 1\n2: x", p10Result{Out: "\"2\": x\nabc: 1\n"}},
	{Clean, "Clean", "yaml pod", "apiVersion: v1\nkind: Pod\nmetadata:\n  name: p\n  namespace: ns\n  uid: abc\nspec:\n  nodeName: node-1\n  serviceAccount: default\n  serviceAccountName: default\n  restartPolicy: Always\n  volumes:\n  - name: default-token-abc\n    secret:\n      secretName: default-token-abc\n  - name: data\n    emptyDir: {}\n  containers:\n  - name: app\n    image: nginx\n    imagePullPolicy: Always\n    volumeMounts:\n    - name: default-token-abc\n      mountPath: /var/run/secrets\n    - name: data\n      mountPath: /data\nstatus:\n  phase: Running\n", p10Result{Out: "apiVersion: v1\nkind: Pod\nmetadata:\n    name: p\n    namespace: ns\nspec:\n    containers:\n        - image: nginx\n          name: app\n          volumeMounts:\n            - mountPath: /data\n              name: data\n    serviceAccountName: default\n    volumes:\n        - name: data\n"}},
	{Clean, "Clean", "yaml deployment", "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: test-deployment\n  namespace: test-namespace\n  creationTimestamp: \"2023-01-01T00:00:00Z\"\n  annotations:\n    kubectl.kubernetes.io/last-applied-configuration: |\n      {\"apiVersion\":\"apps/v1\"}\n    my-custom-annotation: \"keep-this\"\nspec:\n  replicas: 3\n  progressDeadlineSeconds: 600\n  revisionHistoryLimit: 10\n  strategy:\n    type: RollingUpdate\n  template:\n    metadata:\n      labels:\n        app: test-app\n    spec:\n      restartPolicy: Always\n      dnsPolicy: ClusterFirst\n      terminationGracePeriodSeconds: 30\n      containers:\n      - name: test-container\n        image: nginx:latest\n        imagePullPolicy: IfNotPresent\n        terminationMessagePath: /dev/termination-log\n        terminationMessagePolicy: File\n        ports:\n        - containerPort: 80\nstatus:\n  replicas: 3\n", p10Result{Out: "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n    annotations:\n        my-custom-annotation: keep-this\n    name: test-deployment\n    namespace: test-namespace\nspec:\n    replicas: 3\n    template:\n        metadata:\n            labels:\n                app: test-app\n        spec:\n            containers:\n                - image: nginx:latest\n                  name: test-container\n                  ports:\n                    - containerPort: 80\n"}},
	{Clean, "Clean", "yaml list", "kind: List\nitems:\n- kind: Service\n  metadata:\n    name: s\n  spec:\n    type: ClusterIP\n    sessionAffinity: None\n- kind: Pod\n  spec:\n    nodeName: n\n", p10Result{Out: "items:\n    - kind: Service\n      metadata:\n        name: s\n    - kind: Pod\nkind: List\nmetadata: {}\n"}},
	{CleanYAMLToJSON, "CleanYAMLToJSON", "whitespace only", "   ", p10Result{}},
	{CleanYAMLToJSON, "CleanYAMLToJSON", "invalid yaml", "a: [", p10Result{Err: "failed to parse YAML: yaml: line 1: did not find expected node content"}},
	{CleanYAMLToJSON, "CleanYAMLToJSON", "yaml with infinity", "x: .inf", p10Result{Err: "failed to convert to JSON: json: unsupported value: +Inf"}},
	{CleanYAMLToJSON, "CleanYAMLToJSON", "yaml service", "kind: Service\nmetadata:\n  name: s\nspec:\n  type: ClusterIP\n  ports:\n  - port: 80\n    protocol: TCP\n", p10Result{Out: "{\"kind\":\"Service\",\"metadata\":{\"name\":\"s\"},\"spec\":{\"ports\":[{\"port\":80}]}}"}},
	{neatServiceAccount, "neatServiceAccount", "no volumes or containers", "{\"spec\":{\"serviceAccount\":\"sa\"}}", p10Result{Out: "{\"spec\":{}}"}},
	{neatServiceAccount, "neatServiceAccount", "tokens at the end", "{\"spec\":{\"volumes\":[{\"name\":\"keep\"},{\"name\":\"default-token-z\"}],\"containers\":[{\"volumeMounts\":[{\"name\":\"keep\"},{\"name\":\"default-token-z\"}]},{\"name\":\"no-mounts\"}]}}", p10Result{Out: "{\"spec\":{\"volumes\":[{\"name\":\"keep\"}],\"containers\":[{\"volumeMounts\":[{\"name\":\"keep\"}]},{\"name\":\"no-mounts\"}]}}"}},
	{neatServiceAccount, "neatServiceAccount", "token prefix must be at the start", "{\"spec\":{\"volumes\":[{\"name\":\"my-default-token-a\"},{\"name\":\"default-token\"},{}],\"containers\":[{\"volumeMounts\":[{\"name\":\"x-default-token-a\"}]}]}}", p10Result{Out: "{\"spec\":{\"volumes\":[{\"name\":\"my-default-token-a\"},{\"name\":\"default-token\"},{}],\"containers\":[{\"volumeMounts\":[{\"name\":\"x-default-token-a\"}]}]}}"}},
	{neatServiceAccount, "neatServiceAccount", "three tokens in a row", "{\"spec\":{\"volumes\":[{\"name\":\"default-token-1\"},{\"name\":\"default-token-2\"},{\"name\":\"default-token-3\"}],\"containers\":[{\"volumeMounts\":[{\"name\":\"default-token-1\"},{\"name\":\"default-token-2\"},{\"name\":\"default-token-3\"}]}]}}", p10Result{Out: "{\"spec\":{\"volumes\":[{\"name\":\"default-token-2\"}],\"containers\":[{\"volumeMounts\":[{\"name\":\"default-token-2\"}]}]}}"}},
	{neatEmpty, "neatEmpty", "nothing empty", "{\"a\":1,\"b\":\"\",\"c\":[1],\"d\":{\"e\":null}}", p10Result{Out: "{\"a\":1,\"b\":\"\",\"c\":[1],\"d\":{\"e\":null}}"}},
	{neatEmpty, "neatEmpty", "empties at several depths", "{\"a\":{},\"b\":[],\"c\":{\"d\":{\"e\":{}},\"f\":1},\"g\":[[],{\"h\":[]},2],\"i\":[{}]}", p10Result{Out: "{\"c\":{\"f\":1},\"g\":[{\"h\":[]},2]}"}},
	{neatEmpty, "neatEmpty", "keys with path characters", "{\"a.b\":{},\"w*\":[],\"q?\":{},\"p|q\":{},\"#\":[],\"x\":{\"y.z\":[]}}", p10Result{Out: "{\"a.b\":{},\"w*\":[],\"q?\":{},\"p|q\":{},\"#\":[],\"x\":{\"y.z\":[]}}"}},
	{neatEmpty, "neatEmpty", "dotted key shadows a nested empty string", "{\"a.b\":{},\"a\":{\"b\":\"\"}}", p10Result{Out: "{\"a.b\":{},\"a\":{\"b\":\"\"}}"}},
	{neatEmpty, "neatEmpty", "wildcard key matches an earlier key", "{\"wx\":\"\",\"w*\":[]}", p10Result{Out: "{\"wx\":\"\",\"w*\":[]}"}},
	{neatEmpty, "neatEmpty", "root empty", "{}", p10Result{Panic: "runtime error: slice bounds out of range [1:0]"}},
	{neatServiceDefaults, "neatServiceDefaults", "all defaults", "{\"spec\":{\"type\":\"ClusterIP\",\"sessionAffinity\":\"None\",\"internalTrafficPolicy\":\"Cluster\",\"ipFamilyPolicy\":\"SingleStack\",\"ipFamilies\":[\"IPv4\"],\"clusterIP\":\"1.2.3.4\",\"clusterIPs\":[\"1.2.3.4\"],\"ports\":[{\"protocol\":\"TCP\",\"port\":1},{\"protocol\":\"SCTP\",\"port\":2},{\"port\":3,\"protocol\":\"tcp\"}]}}", p10Result{Out: "{\"spec\":{\"ports\":[{\"port\":1},{\"port\":2,\"protocol\":\"SCTP\"},{\"port\":3,\"protocol\":\"tcp\"}]}}"}},
	{neatServiceDefaults, "neatServiceDefaults", "number and null values", "{\"spec\":{\"type\":1,\"sessionAffinity\":null,\"ipFamilies\":[],\"ports\":[]}}", p10Result{Out: "{\"spec\":{\"type\":1,\"sessionAffinity\":null,\"ipFamilies\":[],\"ports\":[]}}"}},
	{neatServiceDefaults, "neatServiceDefaults", "non-object ports", "{\"spec\":{\"ports\":[80,\"x\",null,{\"protocol\":\"TCP\"}]}}", p10Result{Out: "{\"spec\":{\"ports\":[{},{},{},{}]}}"}},
	{neatServiceDefaults, "neatServiceDefaults", "no spec", "{\"kind\":\"Service\"}", p10Result{Out: "{\"kind\":\"Service\"}"}},
	{neatDeploymentDefaults, "neatDeploymentDefaults", "defaults with integer-looking values", "{\"spec\":{\"progressDeadlineSeconds\":600.0,\"revisionHistoryLimit\":\"10\",\"strategy\":{\"type\":\"RollingUpdate\"},\"template\":{\"spec\":{\"dnsPolicy\":\"ClusterFirst\"}}}}", p10Result{Out: "{\"spec\":{\"revisionHistoryLimit\":\"10\",\"strategy\":{},\"template\":{\"spec\":{}}}}"}},
	{neatDeploymentDefaults, "neatDeploymentDefaults", "strategy type not a string", "{\"spec\":{\"strategy\":{\"type\":[\"RollingUpdate\"]},\"revisionHistoryLimit\":10}}", p10Result{Out: "{\"spec\":{\"strategy\":{\"type\":[\"RollingUpdate\"]}}}"}},
	{neatPodDefaults, "neatPodDefaults", "pod spec at spec", "{\"spec\":{\"restartPolicy\":\"Always\",\"dnsPolicy\":\"ClusterFirst\",\"terminationGracePeriodSeconds\":30,\"containers\":[{\"name\":\"a\",\"imagePullPolicy\":\"IfNotPresent\"},{\"name\":\"b\",\"terminationMessagePath\":\"/dev/termination-log\",\"terminationMessagePolicy\":\"File\",\"imagePullPolicy\":\"Never\"}]}}", p10Result{Out: "{\"spec\":{\"containers\":[{\"name\":\"a\"},{\"imagePullPolicy\":\"Never\",\"name\":\"b\"}]}}"}},
	{neatPodDefaults, "neatPodDefaults", "pod spec in template wins", "{\"spec\":{\"restartPolicy\":\"Always\",\"containers\":[{\"imagePullPolicy\":\"Always\"}],\"template\":{\"spec\":{\"restartPolicy\":\"Always\",\"containers\":[{\"imagePullPolicy\":\"Always\"}]}}}}", p10Result{Out: "{\"spec\":{\"restartPolicy\":\"Always\",\"containers\":[{\"imagePullPolicy\":\"Always\"}],\"template\":{\"spec\":{\"containers\":[{}]}}}}"}},
	{neatPodDefaults, "neatPodDefaults", "empty containers left as they are", "{\"spec\":{\"containers\":[]}}", p10Result{Out: "{\"spec\":{\"containers\":[]}}"}},
	{neatPodDefaults, "neatPodDefaults", "containers not an array", "{\"spec\":{\"containers\":{\"imagePullPolicy\":\"Always\"}}}", p10Result{Out: "{\"spec\":{\"containers\":{\"imagePullPolicy\":\"Always\"}}}"}},
	{neatPodDefaults, "neatPodDefaults", "template spec that is null", "{\"spec\":{\"template\":{\"spec\":null},\"restartPolicy\":\"Always\"}}", p10Result{Out: "{\"spec\":{\"template\":{\"spec\":null},\"restartPolicy\":\"Always\"}}"}},
}

func TestChar_P10_Outputs(t *testing.T) {
	for _, c := range p10Cases {
		t.Run(c.fnName+"/"+c.name, func(t *testing.T) {
			got := p10Call(c.fn, c.in)
			if got != c.want {
				t.Errorf("input %q\n got: %#v\nwant: %#v", c.in, got, c.want)
			}
		})
	}
}

var p10Pairs = []struct {
	name     string
	new, old func(string) (string, error)
}{
	{"Clean", Clean, p10OldClean},
	{"CleanYAMLToJSON", CleanYAMLToJSON, p10OldCleanYAMLToJSON},
	{"Neat", Neat, p10OldNeat},
	{"neatServiceAccount", neatServiceAccount, p10OldNeatServiceAccount},
	{"neatEmpty", neatEmpty, p10OldNeatEmpty},
	{"neatServiceDefaults", neatServiceDefaults, p10OldNeatServiceDefaults},
	{"neatDeploymentDefaults", neatDeploymentDefaults, p10OldNeatDeploymentDefaults},
	{"neatPodDefaults", neatPodDefaults, p10OldNeatPodDefaults},
}

func p10Compare(t *testing.T, in string) {
	t.Helper()
	for _, p := range p10Pairs {
		if !gjson.Valid(in) && !p10Exported(p.name) {
			// The old unexported helpers are not deterministic on invalid JSON: they delete their defaults
			// in map order. Neat rejects invalid JSON before it calls them.
			continue
		}
		got, want := p10Call(p.new, in), p10Call(p.old, in)
		if got != want {
			t.Fatalf("%s differs from the old code on %q\n new: %#v\n old: %#v", p.name, in, got, want)
		}
	}
}

func p10Exported(name string) bool {
	return strings.ToUpper(name[:1]) == name[:1]
}

// TestChar_P10_Differential compares every target with a copy of the code before the refactor
// (the p10Old functions below) over generated manifests, as JSON and as YAML.
func TestChar_P10_Differential(t *testing.T) {
	gen := p10Gen{r: rand.New(rand.NewSource(10))}
	for i := 0; i < 1000; i++ {
		obj := gen.manifest(0)
		js, err := p10Marshal(gen, obj)
		if err != nil {
			t.Fatal(err)
		}
		ys, err := yaml.Marshal(obj)
		if err != nil {
			t.Fatal(err)
		}
		p10Compare(t, js)
		p10Compare(t, string(ys))
	}
	for _, c := range p10Cases {
		p10Compare(t, c.in)
	}
}

func FuzzChar_P10_Differential(f *testing.F) {
	for _, c := range p10Cases {
		f.Add(c.in)
	}
	f.Fuzz(func(t *testing.T, in string) {
		p10Compare(t, in)
	})
}

func p10Marshal(gen p10Gen, obj interface{}) (string, error) {
	var b []byte
	var err error
	if gen.maybe() {
		b, err = json.MarshalIndent(obj, gen.pick("", "  ").(string), "  ")
	} else {
		b, err = json.Marshal(obj)
	}
	return string(b), err
}

type p10Gen struct{ r *rand.Rand }

func (g p10Gen) maybe() bool { return g.r.Intn(2) == 0 }

func (g p10Gen) pick(vs ...interface{}) interface{} { return vs[g.r.Intn(len(vs))] }

func (g p10Gen) manifest(depth int) map[string]interface{} {
	m := map[string]interface{}{}
	if g.r.Intn(5) > 0 {
		m["kind"] = g.pick("Pod", "Service", "Deployment", "List", "ConfigMap", "")
	}
	if g.maybe() {
		m["metadata"] = g.metadata()
	}
	if g.r.Intn(4) > 0 {
		m["spec"] = g.spec()
	}
	if g.maybe() {
		m["status"] = g.pick(map[string]interface{}{"phase": "Running"}, map[string]interface{}{})
	}
	if m["kind"] == "List" && depth < 2 {
		m["items"] = g.items(depth)
	}
	if g.r.Intn(4) == 0 {
		m[g.pick("a.b", "w*", "x|y", "data").(string)] = g.pick(map[string]interface{}{}, []interface{}{}, "", 0, []interface{}{map[string]interface{}{}})
	}
	return m
}

func (g p10Gen) metadata() map[string]interface{} {
	m := map[string]interface{}{}
	g.set(m, "name", "app")
	g.set(m, "namespace", "ns")
	g.set(m, "uid", "u-1")
	g.set(m, "labels", g.pick(map[string]interface{}{"app": "a"}, map[string]interface{}{}))
	g.set(m, "annotations", map[string]interface{}{
		"kubectl.kubernetes.io/last-applied-configuration": "{}",
		"keep": g.pick("x", ""),
	})
	return m
}

func (g p10Gen) set(m map[string]interface{}, key string, v interface{}) {
	if g.maybe() {
		m[key] = v
	}
}

func (g p10Gen) spec() map[string]interface{} {
	s := g.podSpec()
	if g.maybe() {
		g.serviceSpec(s)
	}
	if g.maybe() {
		g.deploymentSpec(s)
	}
	return s
}

func (g p10Gen) podSpec() map[string]interface{} {
	s := map[string]interface{}{}
	g.set(s, "nodeName", "node-1")
	g.set(s, "serviceAccount", "sa")
	g.set(s, "restartPolicy", g.pick("Always", "Never"))
	g.set(s, "dnsPolicy", g.pick("ClusterFirst", "Default"))
	g.set(s, "terminationGracePeriodSeconds", g.pick(30, 60, "30"))
	g.set(s, "volumes", g.named())
	g.set(s, "containers", g.containers())
	return s
}

func (g p10Gen) serviceSpec(s map[string]interface{}) {
	g.set(s, "type", g.pick("ClusterIP", "NodePort"))
	g.set(s, "sessionAffinity", g.pick("None", "ClientIP"))
	g.set(s, "internalTrafficPolicy", g.pick("Cluster", "Local"))
	g.set(s, "ipFamilyPolicy", g.pick("SingleStack", "PreferDualStack"))
	g.set(s, "ipFamilies", g.pick([]interface{}{"IPv4"}, []interface{}{"IPv4", "IPv6"}, "IPv4", []interface{}{}))
	g.set(s, "clusterIP", "10.0.0.1")
	g.set(s, "clusterIPs", []interface{}{"10.0.0.1"})
	g.set(s, "ports", g.ports())
}

func (g p10Gen) ports() []interface{} {
	ports := []interface{}{}
	for i := g.r.Intn(4); i > 0; i-- {
		p := map[string]interface{}{"port": 80 + i}
		g.set(p, "protocol", g.pick("TCP", "UDP"))
		g.set(p, "name", g.pick("http", ""))
		ports = append(ports, p)
	}
	return ports
}

func (g p10Gen) deploymentSpec(s map[string]interface{}) {
	g.set(s, "progressDeadlineSeconds", g.pick(600, 300))
	g.set(s, "revisionHistoryLimit", g.pick(10, 3))
	g.set(s, "strategy", map[string]interface{}{"type": g.pick("RollingUpdate", "Recreate")})
	g.set(s, "template", map[string]interface{}{"spec": g.podSpec()})
}

func (g p10Gen) named() []interface{} {
	list := []interface{}{}
	for i := g.r.Intn(5); i > 0; i-- {
		v := map[string]interface{}{"name": g.pick("default-token-a", "default-token-b", "data", "x-default-token")}
		g.set(v, "emptyDir", map[string]interface{}{})
		list = append(list, v)
	}
	return list
}

func (g p10Gen) containers() []interface{} {
	list := []interface{}{}
	for i := g.r.Intn(3); i > 0; i-- {
		c := map[string]interface{}{"name": "c"}
		g.set(c, "imagePullPolicy", g.pick("Always", "IfNotPresent", "Never"))
		g.set(c, "terminationMessagePath", g.pick("/dev/termination-log", "/tmp/log"))
		g.set(c, "terminationMessagePolicy", g.pick("File", "FallbackToLogsOnError"))
		g.set(c, "volumeMounts", g.named())
		g.set(c, "env", []interface{}{})
		list = append(list, c)
	}
	return list
}

func (g p10Gen) items(depth int) []interface{} {
	items := []interface{}{}
	for i := g.r.Intn(4); i > 0; i-- {
		switch g.r.Intn(12) {
		case 0:
			items = append(items, g.pick("", 5, "a string item that is long enough"))
		case 1:
			items = append(items, "short")
		default:
			items = append(items, g.manifest(depth+1))
		}
	}
	return items
}

// The code of neat.go before the refactor, kept as the oracle of TestChar_P10_Differential.

func p10OldClean(in string) (string, error) {
	trimmed := strings.TrimSpace(in)
	if trimmed == "" {
		return "", nil
	}

	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		cleaned, err := p10OldNeat(in)
		if err != nil {
			return in, err
		}
		return cleaned, nil
	}

	cleaned, err := p10OldCleanYAMLToJSON(in)
	if err != nil {
		return in, err
	}

	var obj interface{}
	if err := json.Unmarshal([]byte(cleaned), &obj); err != nil {
		return in, err
	}

	yamlBytes, err := yaml.Marshal(obj)
	if err != nil {
		return in, err
	}

	return string(yamlBytes), nil
}

func p10OldCleanYAMLToJSON(yamlStr string) (string, error) {
	if strings.TrimSpace(yamlStr) == "" {
		return "", nil
	}

	var obj interface{}
	if err := yaml.Unmarshal([]byte(yamlStr), &obj); err != nil {
		return "", fmt.Errorf("failed to parse YAML: %w", err)
	}

	jsonBytes, err := json.Marshal(obj)
	if err != nil {
		return "", fmt.Errorf("failed to convert to JSON: %w", err)
	}

	return p10OldNeat(string(jsonBytes))
}

func p10OldNeat(in string) (string, error) {
	var err error
	draft := in

	if in == "" {
		return draft, fmt.Errorf("error in neat, input json is empty")
	}
	if !gjson.Valid(in) {
		return draft, fmt.Errorf("error in neat, input is not a valid json: %s", in[:20])
	}

	kind := gjson.Get(in, "kind").String()

	if kind == "List" {
		items := gjson.Get(draft, "items").Array()
		for i, item := range items {
			itemNeat, err := p10OldNeat(item.String())
			if err != nil {
				continue
			}
			draft, err = sjson.SetRaw(draft, fmt.Sprintf("items.%d", i), itemNeat)
			if err != nil {
				continue
			}
		}
		draft, err = p10OldNeatMetadata(draft)
		if err != nil {
			return draft, fmt.Errorf("error in neatMetadata : %v", err)
		}
		return draft, nil
	}

	draft, err = p10OldNeatDefaults(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatDefaults : %v", err)
	}

	draft, err = p10OldNeatScheduler(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatScheduler : %v", err)
	}
	if kind == "Pod" {
		draft, err = p10OldNeatServiceAccount(draft)
		if err != nil {
			return draft, fmt.Errorf("error in neatServiceAccount : %v", err)
		}
	}

	draft, err = p10OldNeatMetadata(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatMetadata : %v", err)
	}
	draft, err = p10OldNeatStatus(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatStatus : %v", err)
	}
	draft, err = p10OldNeatEmpty(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatEmpty : %v", err)
	}

	return draft, nil
}

func p10OldNeatMetadata(in string) (string, error) {
	var err error
	in, err = sjson.Delete(in, `metadata.annotations.kubectl\.kubernetes\.io/last-applied-configuration`)
	if err != nil {
		return in, fmt.Errorf("error deleting last-applied-configuration : %v", err)
	}
	newMeta := gjson.Get(in, "{metadata.name,metadata.namespace,metadata.labels,metadata.annotations}")
	in, err = sjson.Set(in, "metadata", newMeta.Value())
	if err != nil {
		return in, fmt.Errorf("error setting new metadata : %v", err)
	}
	return in, nil
}

func p10OldNeatStatus(in string) (string, error) {
	return sjson.Delete(in, "status")
}

func p10OldNeatScheduler(in string) (string, error) {
	return sjson.Delete(in, "spec.nodeName")
}

func p10OldNeatServiceAccount(in string) (string, error) {
	var err error

	for vi, v := range gjson.Get(in, "spec.volumes").Array() {
		vname := v.Get("name").String()
		if strings.HasPrefix(vname, "default-token-") {
			in, err = sjson.Delete(in, fmt.Sprintf("spec.volumes.%d", vi))
			if err != nil {
				continue
			}
		}
	}
	for ci, c := range gjson.Get(in, "spec.containers").Array() {
		for vmi, vm := range c.Get("volumeMounts").Array() {
			vmname := vm.Get("name").String()
			if strings.HasPrefix(vmname, "default-token-") {
				in, err = sjson.Delete(in, fmt.Sprintf("spec.containers.%d.volumeMounts.%d", ci, vmi))
				if err != nil {
					continue
				}
			}
		}
	}
	in, _ = sjson.Delete(in, "spec.serviceAccount")

	return in, nil
}

func p10OldNeatEmpty(in string) (string, error) {
	var err error
	jsonResult := gjson.Parse(in)
	var empties []string
	p10OldFindEmptyPathsRecursive(jsonResult, "", &empties)
	for _, emptyPath := range empties {
		emptyPathParts := strings.Split(emptyPath, ".")
		for i := len(emptyPathParts); i > 0; i-- {
			curPath := strings.Join(emptyPathParts[:i], ".")
			cur := gjson.Get(in, curPath)
			if p10OldIsResultEmpty(cur) {
				in, err = sjson.Delete(in, curPath)
				if err != nil {
					continue
				}
			}
		}
	}
	return in, nil
}

func p10OldFindEmptyPathsRecursive(cur gjson.Result, path string, res *[]string) {
	if p10OldIsResultEmpty(cur) {
		*res = append(*res, path[1:])
		return
	}
	if !(cur.IsArray() || cur.IsObject()) {
		return
	}
	index := -1
	cur.ForEach(func(k gjson.Result, v gjson.Result) bool {
		var newPath string
		if cur.IsArray() {
			index++
			newPath = fmt.Sprintf("%s.%d", path, index)
		} else {
			newPath = fmt.Sprintf("%s.%s", path, k.Str)
		}
		p10OldFindEmptyPathsRecursive(v, newPath, res)
		return true
	})
}

func p10OldIsResultEmpty(j gjson.Result) bool {
	v := j.Value()
	switch vt := v.(type) {
	case []interface{}:
		return len(vt) == 0
	case map[string]interface{}:
		return len(vt) == 0
	}
	return false
}

func p10OldNeatDefaults(in string) (string, error) {
	kind := gjson.Get(in, "kind").String()

	switch kind {
	case "Service":
		return p10OldNeatServiceDefaults(in)
	case "Deployment":
		return p10OldNeatDeploymentDefaults(in)
	default:
		return p10OldNeatCommonDefaults(in)
	}
}

func p10OldNeatServiceDefaults(in string) (string, error) {
	var err error
	result := in

	serviceDefaults := map[string]interface{}{
		"spec.type":                  "ClusterIP",
		"spec.sessionAffinity":       "None",
		"spec.internalTrafficPolicy": "Cluster",
		"spec.ipFamilyPolicy":        "SingleStack",
	}

	for path, defaultValue := range serviceDefaults {
		if gjson.Get(result, path).Value() == defaultValue {
			result, err = sjson.Delete(result, path)
			if err != nil {
				continue
			}
		}
	}

	ipFamilies := gjson.Get(result, "spec.ipFamilies")
	if ipFamilies.IsArray() {
		families := ipFamilies.Array()
		if len(families) == 1 && families[0].String() == "IPv4" {
			result, _ = sjson.Delete(result, "spec.ipFamilies")
		}
	}

	result, _ = sjson.Delete(result, "spec.clusterIP")
	result, _ = sjson.Delete(result, "spec.clusterIPs")

	ports := gjson.Get(result, "spec.ports")
	if ports.IsArray() {
		var cleanedPorts []interface{}
		for _, port := range ports.Array() {
			portMap := port.Map()
			cleanedPort := make(map[string]interface{})

			for key, value := range portMap {
				if key == "protocol" && value.String() == "TCP" {
					continue
				}
				cleanedPort[key] = value.Value()
			}
			cleanedPorts = append(cleanedPorts, cleanedPort)
		}

		if len(cleanedPorts) > 0 {
			result, _ = sjson.Set(result, "spec.ports", cleanedPorts)
		}
	}

	return result, nil
}

func p10OldNeatDeploymentDefaults(in string) (string, error) {
	var err error
	result := in

	deploymentDefaults := map[string]interface{}{
		"spec.progressDeadlineSeconds": float64(600),
		"spec.revisionHistoryLimit":    float64(10),
	}

	for path, defaultValue := range deploymentDefaults {
		if gjson.Get(result, path).Value() == defaultValue {
			result, err = sjson.Delete(result, path)
			if err != nil {
				continue
			}
		}
	}

	if gjson.Get(result, "spec.strategy.type").String() == "RollingUpdate" {
		result, _ = sjson.Delete(result, "spec.strategy.type")
	}

	return p10OldNeatPodDefaults(result)
}

func p10OldNeatPodDefaults(in string) (string, error) {
	var err error
	result := in

	podSpecPath := "spec"
	if gjson.Get(result, "spec.template.spec").Exists() {
		podSpecPath = "spec.template.spec"
	}

	podDefaults := map[string]interface{}{
		podSpecPath + ".restartPolicy":                 "Always",
		podSpecPath + ".dnsPolicy":                     "ClusterFirst",
		podSpecPath + ".terminationGracePeriodSeconds": float64(30),
	}

	for path, defaultValue := range podDefaults {
		if gjson.Get(result, path).Value() == defaultValue {
			result, err = sjson.Delete(result, path)
			if err != nil {
				continue
			}
		}
	}

	containers := gjson.Get(result, podSpecPath+".containers")
	if containers.IsArray() {
		var cleanedContainers []interface{}
		for _, container := range containers.Array() {
			cleanedContainer := p10OldCleanContainer(container.Raw)
			var containerObj interface{}
			if err := json.Unmarshal([]byte(cleanedContainer), &containerObj); err == nil {
				cleanedContainers = append(cleanedContainers, containerObj)
			}
		}

		if len(cleanedContainers) > 0 {
			result, _ = sjson.Set(result, podSpecPath+".containers", cleanedContainers)
		}
	}

	return result, nil
}

func p10OldCleanContainer(containerJSON string) string {
	result := containerJSON

	containerDefaults := map[string]interface{}{
		"imagePullPolicy":          "Always",
		"terminationMessagePath":   "/dev/termination-log",
		"terminationMessagePolicy": "File",
	}

	if gjson.Get(result, "imagePullPolicy").String() == "IfNotPresent" {
		result, _ = sjson.Delete(result, "imagePullPolicy")
	}

	for path, defaultValue := range containerDefaults {
		if gjson.Get(result, path).Value() == defaultValue {
			result, _ = sjson.Delete(result, path)
		}
	}

	return result
}

func p10OldNeatCommonDefaults(in string) (string, error) {
	return p10OldNeatPodDefaults(in)
}
