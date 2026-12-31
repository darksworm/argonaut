#!/usr/bin/env bash
set -euo pipefail

synced_apps=(rollout-bluegreen rollout-canary test-dev test-prod)
apps_that_sync_themselves=(rollout-canary test-dev test-prod)

prepare_the_demo_apps() {
  remove_the_history_app
  wait_until_the_apps_exist
  start_the_canary_from_scratch
  sync_the_apps
  pause_the_canary_halfway
  make_fresh_pod_events
}

remove_the_history_app() {
  if in_cluster -n argocd get application history-demo >/dev/null 2>&1; then
    argocd app delete history-demo --yes
    in_cluster -n argocd wait application/history-demo --for=delete --timeout=120s
  fi
}

wait_until_the_apps_exist() {
  in_cluster -n argocd wait "${synced_apps[@]/#/application/}" application/app-of-apps application/test-staging --for=create --timeout=120s
}

start_the_canary_from_scratch() {
  argocd app set rollout-canary --sync-policy none
  in_cluster -n argonaut-demo delete rollout canary-demo --ignore-not-found
}

sync_the_apps() {
  for app in "${synced_apps[@]}"; do
    argocd app sync "$app" >/dev/null
  done
  argocd app wait "${synced_apps[@]}" --health --timeout 300 >/dev/null
  for app in "${apps_that_sync_themselves[@]}"; do
    argocd app set "$app" --sync-policy automated
  done
  argocd app set rollout-bluegreen --sync-policy none
}

pause_the_canary_halfway() {
  in_cluster -n argonaut-demo patch rollout canary-demo --type json \
    -p '[{"op":"replace","path":"/spec/template/spec/containers/0/image","value":"nginx:1.26"}]'
  in_cluster -n argonaut-demo wait rollout/canary-demo --for=jsonpath='{.status.phase}'=Paused --timeout=180s
}

make_fresh_pod_events() {
  in_cluster -n argonaut-demo delete pods -l app=bluegreen-demo
  argocd app wait rollout-bluegreen --health --timeout 180 >/dev/null
}

in_cluster() {
  kubectl --context k3d-argocd-demo "$@"
}

prepare_the_demo_apps
