/*
Copyright © 2019 Itay Shakury @itaysk

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package neat

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"gopkg.in/yaml.v3"
)

func Clean(in string) (string, error) {
	trimmed := strings.TrimSpace(in)
	if trimmed == "" {
		return "", nil
	}

	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		cleaned, err := Neat(in)
		if err != nil {
			return in, err
		}
		return cleaned, nil
	}

	return cleanYAML(in)
}

func cleanYAML(in string) (string, error) {
	cleaned, err := CleanYAMLToJSON(in)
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

func CleanYAMLToJSON(yamlStr string) (string, error) {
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

	return Neat(string(jsonBytes))
}

func Neat(in string) (string, error) {
	draft := in

	if in == "" {
		return draft, fmt.Errorf("error in neat, input json is empty")
	}
	if !gjson.Valid(in) {
		return draft, fmt.Errorf("error in neat, input is not a valid json: %s", in[:20])
	}

	kind := gjson.Get(in, "kind").String()
	if kind == "List" {
		return neatList(draft)
	}

	draft, err := neatKindDefaults(draft, kind)
	if err != nil {
		return draft, err
	}
	return neatGeneral(draft)
}

func neatList(draft string) (string, error) {
	items := gjson.Get(draft, "items").Array()
	for i, item := range items {
		itemNeat, err := Neat(item.String())
		if err != nil {
			continue
		}
		draft, _ = sjson.SetRaw(draft, fmt.Sprintf("items.%d", i), itemNeat)
	}
	draft, err := neatMetadata(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatMetadata : %v", err)
	}
	return draft, nil
}

func neatKindDefaults(draft, kind string) (string, error) {
	draft, err := neatDefaults(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatDefaults : %v", err)
	}
	draft, err = neatScheduler(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatScheduler : %v", err)
	}
	if kind == "Pod" {
		draft, err = neatServiceAccount(draft)
		if err != nil {
			return draft, fmt.Errorf("error in neatServiceAccount : %v", err)
		}
	}
	return draft, nil
}

func neatGeneral(draft string) (string, error) {
	draft, err := neatMetadata(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatMetadata : %v", err)
	}
	draft, err = neatStatus(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatStatus : %v", err)
	}
	draft, err = neatEmpty(draft)
	if err != nil {
		return draft, fmt.Errorf("error in neatEmpty : %v", err)
	}
	return draft, nil
}

func neatMetadata(in string) (string, error) {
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

func neatStatus(in string) (string, error) {
	return sjson.Delete(in, "status")
}

func neatScheduler(in string) (string, error) {
	return sjson.Delete(in, "spec.nodeName")
}

func neatServiceAccount(in string) (string, error) {

	in = deleteDefaultTokenVolumes(in)
	for ci, c := range gjson.Get(in, "spec.containers").Array() {
		in = deleteDefaultTokenMounts(in, ci, c)
	}
	in, _ = sjson.Delete(in, "spec.serviceAccount")

	return in, nil
}

func deleteDefaultTokenVolumes(in string) string {
	for vi, v := range gjson.Get(in, "spec.volumes").Array() {
		if strings.HasPrefix(v.Get("name").String(), "default-token-") {
			in, _ = sjson.Delete(in, fmt.Sprintf("spec.volumes.%d", vi))
		}
	}
	return in
}

func deleteDefaultTokenMounts(in string, ci int, container gjson.Result) string {
	for vmi, vm := range container.Get("volumeMounts").Array() {
		if strings.HasPrefix(vm.Get("name").String(), "default-token-") {
			in, _ = sjson.Delete(in, fmt.Sprintf("spec.containers.%d.volumeMounts.%d", ci, vmi))
		}
	}
	return in
}

func neatEmpty(in string) (string, error) {
	jsonResult := gjson.Parse(in)
	var empties []string
	findEmptyPathsRecursive(jsonResult, "", &empties)
	for _, emptyPath := range empties {
		in = deleteEmptyPath(in, emptyPath)
	}
	return in, nil
}

func deleteEmptyPath(in, emptyPath string) string {
	emptyPathParts := strings.Split(emptyPath, ".")
	for i := len(emptyPathParts); i > 0; i-- {
		curPath := strings.Join(emptyPathParts[:i], ".")
		if isResultEmpty(gjson.Get(in, curPath)) {
			in, _ = sjson.Delete(in, curPath)
		}
	}
	return in
}

func findEmptyPathsRecursive(cur gjson.Result, path string, res *[]string) {
	if isResultEmpty(cur) {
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
		findEmptyPathsRecursive(v, newPath, res)
		return true
	})
}

func isResultEmpty(j gjson.Result) bool {
	v := j.Value()
	switch vt := v.(type) {
	case []interface{}:
		return len(vt) == 0
	case map[string]interface{}:
		return len(vt) == 0
	}
	return false
}

func neatDefaults(in string) (string, error) {
	kind := gjson.Get(in, "kind").String()

	switch kind {
	case "Service":
		return neatServiceDefaults(in)
	case "Deployment":
		return neatDeploymentDefaults(in)
	default:
		return neatCommonDefaults(in)
	}
}

func neatServiceDefaults(in string) (string, error) {
	serviceDefaults := map[string]interface{}{
		"spec.type":                  "ClusterIP",
		"spec.sessionAffinity":       "None",
		"spec.internalTrafficPolicy": "Cluster",
		"spec.ipFamilyPolicy":        "SingleStack",
	}
	result := deleteDefaults(in, serviceDefaults)
	result = deleteDefaultIPFamilies(result)

	result, _ = sjson.Delete(result, "spec.clusterIP")
	result, _ = sjson.Delete(result, "spec.clusterIPs")

	return cleanServicePorts(result), nil
}

func deleteDefaults(in string, defaults map[string]interface{}) string {
	for path, defaultValue := range defaults {
		if gjson.Get(in, path).Value() == defaultValue {
			in, _ = sjson.Delete(in, path)
		}
	}
	return in
}

func deleteDefaultIPFamilies(result string) string {
	ipFamilies := gjson.Get(result, "spec.ipFamilies")
	if !ipFamilies.IsArray() {
		return result
	}
	families := ipFamilies.Array()
	if len(families) == 1 && families[0].String() == "IPv4" {
		result, _ = sjson.Delete(result, "spec.ipFamilies")
	}
	return result
}

func cleanServicePorts(result string) string {
	ports := gjson.Get(result, "spec.ports")
	if !ports.IsArray() {
		return result
	}
	var cleanedPorts []interface{}
	for _, port := range ports.Array() {
		cleanedPorts = append(cleanedPorts, withoutDefaultProtocol(port))
	}
	if len(cleanedPorts) > 0 {
		result, _ = sjson.Set(result, "spec.ports", cleanedPorts)
	}
	return result
}

func withoutDefaultProtocol(port gjson.Result) map[string]interface{} {
	cleanedPort := make(map[string]interface{})
	for key, value := range port.Map() {
		if key == "protocol" && value.String() == "TCP" {
			continue
		}
		cleanedPort[key] = value.Value()
	}
	return cleanedPort
}

func neatDeploymentDefaults(in string) (string, error) {
	deploymentDefaults := map[string]interface{}{
		"spec.progressDeadlineSeconds": float64(600),
		"spec.revisionHistoryLimit":    float64(10),
	}
	result := deleteDefaults(in, deploymentDefaults)

	if gjson.Get(result, "spec.strategy.type").String() == "RollingUpdate" {
		result, _ = sjson.Delete(result, "spec.strategy.type")
	}

	return neatPodDefaults(result)
}

func neatPodDefaults(in string) (string, error) {
	podSpecPath := "spec"
	if gjson.Get(in, "spec.template.spec").Exists() {
		podSpecPath = "spec.template.spec"
	}

	podDefaults := map[string]interface{}{
		podSpecPath + ".restartPolicy":                 "Always",
		podSpecPath + ".dnsPolicy":                     "ClusterFirst",
		podSpecPath + ".terminationGracePeriodSeconds": float64(30),
	}
	result := deleteDefaults(in, podDefaults)

	return cleanPodContainers(result, podSpecPath+".containers"), nil
}

func cleanPodContainers(result, containersPath string) string {
	containers := gjson.Get(result, containersPath)
	if !containers.IsArray() {
		return result
	}
	var cleanedContainers []interface{}
	for _, container := range containers.Array() {
		cleanedContainer := cleanContainer(container.Raw)
		var containerObj interface{}
		if err := json.Unmarshal([]byte(cleanedContainer), &containerObj); err == nil {
			cleanedContainers = append(cleanedContainers, containerObj)
		}
	}
	if len(cleanedContainers) > 0 {
		result, _ = sjson.Set(result, containersPath, cleanedContainers)
	}
	return result
}

func cleanContainer(containerJSON string) string {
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

func neatCommonDefaults(in string) (string, error) {
	return neatPodDefaults(in)
}
