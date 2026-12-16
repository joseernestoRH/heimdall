#!/usr/bin/env ruby
# frozen_string_literal: true

# Offline shape checks for infrastructure/k8s/agent/*.yaml.
# Does not contact a cluster, Docker daemon, or cloud API.

require "yaml"

ROOT = File.expand_path(__dir__)
ERRORS = []

def fail!(msg)
  ERRORS << msg
end

def load_docs(path)
  text = File.read(path)
  YAML.load_stream(text).compact
rescue Psych::SyntaxError => e
  fail!("#{path}: YAML error: #{e.message}")
  []
end

def expect_eq(path, actual, expected, label)
  fail!("#{path}: #{label} expected #{expected.inspect}, got #{actual.inspect}") unless actual == expected
end

def expect_true(path, cond, label)
  fail!("#{path}: #{label}") unless cond
end

def dig(obj, *keys)
  keys.reduce(obj) { |acc, key| acc.is_a?(Hash) ? acc[key] : nil }
end

namespace = load_docs(File.join(ROOT, "namespace.yaml")).fetch(0)
expect_eq("namespace.yaml", dig(namespace, "kind"), "Namespace", "kind")
expect_eq("namespace.yaml", dig(namespace, "metadata", "name"), "heimdall-agent", "metadata.name")

configmap = load_docs(File.join(ROOT, "configmap.yaml")).fetch(0)
expect_eq("configmap.yaml", dig(configmap, "kind"), "ConfigMap", "kind")
expect_eq("configmap.yaml", dig(configmap, "metadata", "namespace"), "heimdall-agent", "namespace")
expect_eq("configmap.yaml", dig(configmap, "data", "policy.json"), "[]", "default policy")
expect_true("configmap.yaml", dig(configmap, "data", "server").to_s.include?(":"), "server must be host:port")

pvc = load_docs(File.join(ROOT, "pvc.yaml")).fetch(0)
expect_eq("pvc.yaml", dig(pvc, "kind"), "PersistentVolumeClaim", "kind")
expect_eq("pvc.yaml", dig(pvc, "metadata", "name"), "heimdall-agent-state", "name")
expect_eq("pvc.yaml", dig(pvc, "spec", "accessModes"), ["ReadWriteOnce"], "accessModes")

deployment = load_docs(File.join(ROOT, "deployment.yaml")).fetch(0)
expect_eq("deployment.yaml", dig(deployment, "kind"), "Deployment", "kind")
expect_eq("deployment.yaml", dig(deployment, "spec", "replicas"), 1, "replicas")
expect_eq("deployment.yaml", dig(deployment, "spec", "strategy", "type"), "Recreate", "strategy")
expect_eq(
  "deployment.yaml",
  dig(deployment, "spec", "template", "spec", "terminationGracePeriodSeconds"),
  30,
  "terminationGracePeriodSeconds"
)
expect_eq(
  "deployment.yaml",
  dig(deployment, "spec", "template", "spec", "automountServiceAccountToken"),
  false,
  "automountServiceAccountToken"
)
expect_true(
  "deployment.yaml",
  dig(deployment, "spec", "template", "spec", "serviceAccountName").nil?,
  "must not set serviceAccountName"
)
expect_true(
  "deployment.yaml",
  dig(deployment, "spec", "template", "spec", "securityContext", "runAsUser").nil?,
  "must not set runAsUser (restricted / arbitrary UID)"
)
expect_true(
  "deployment.yaml",
  dig(deployment, "spec", "template", "spec", "securityContext", "fsGroup").nil?,
  "must not set fsGroup"
)

containers = dig(deployment, "spec", "template", "spec", "containers") || []
expect_eq("deployment.yaml", containers.length, 1, "container count")
agent = containers.fetch(0)
expect_eq("deployment.yaml", dig(agent, "name"), "agent", "container name")
expect_eq("deployment.yaml", dig(agent, "image"), "heimdall-agent:local", "image")
expect_true("deployment.yaml", dig(agent, "ports").nil? || dig(agent, "ports").empty?, "no inbound ports")
expect_true("deployment.yaml", dig(agent, "livenessProbe").nil?, "no liveness probe")
expect_true("deployment.yaml", dig(agent, "readinessProbe").nil?, "no readiness probe")
expect_eq("deployment.yaml", dig(agent, "securityContext", "readOnlyRootFilesystem"), true, "readOnlyRootFilesystem")
expect_eq("deployment.yaml", dig(agent, "securityContext", "allowPrivilegeEscalation"), false, "allowPrivilegeEscalation")
expect_eq("deployment.yaml", dig(agent, "securityContext", "capabilities", "drop"), ["ALL"], "drop ALL")
expect_eq("deployment.yaml", dig(agent, "resources", "requests", "cpu"), "50m", "cpu request")
expect_eq("deployment.yaml", dig(agent, "resources", "requests", "memory"), "64Mi", "memory request")
expect_eq("deployment.yaml", dig(agent, "resources", "limits", "cpu"), "250m", "cpu limit")
expect_eq("deployment.yaml", dig(agent, "resources", "limits", "memory"), "128Mi", "memory limit")

env = {}
(dig(agent, "env") || []).each { |item| env[item["name"]] = item }
%w[
  HEIMDALL_AGENT_SERVER
  HEIMDALL_AGENT_CA_FILE
  HEIMDALL_AGENT_POLICY_FILE
  HEIMDALL_AGENT_STATE_DIR
  HEIMDALL_AGENT_TOKEN_FILE
].each do |name|
  expect_true("deployment.yaml", env.key?(name), "missing env #{name}")
end
expect_eq("deployment.yaml", dig(env["HEIMDALL_AGENT_CA_FILE"], "value"), "/etc/heimdall/tls/ca.crt", "CA path")
expect_eq(
  "deployment.yaml",
  dig(env["HEIMDALL_AGENT_POLICY_FILE"], "value"),
  "/etc/heimdall/config/policy.json",
  "policy path"
)
expect_eq(
  "deployment.yaml",
  dig(env["HEIMDALL_AGENT_STATE_DIR"], "value"),
  "/var/lib/heimdall-agent",
  "state dir"
)
expect_eq(
  "deployment.yaml",
  dig(env["HEIMDALL_AGENT_TOKEN_FILE"], "value"),
  "/etc/heimdall/enrollment/token",
  "token path"
)

mounts = {}
(dig(agent, "volumeMounts") || []).each { |item| mounts[item["name"]] = item }
%w[state policy ca enrollment-token].each do |name|
  expect_true("deployment.yaml", mounts.key?(name), "missing volumeMount #{name}")
end
expect_eq("deployment.yaml", dig(mounts["state"], "mountPath"), "/var/lib/heimdall-agent", "state mount")
expect_eq("deployment.yaml", dig(mounts["policy"], "readOnly"), true, "policy readOnly")
expect_eq("deployment.yaml", dig(mounts["ca"], "readOnly"), true, "ca readOnly")
expect_eq("deployment.yaml", dig(mounts["enrollment-token"], "readOnly"), true, "token readOnly")

volumes = {}
(dig(deployment, "spec", "template", "spec", "volumes") || []).each { |item| volumes[item["name"]] = item }
expect_eq(
  "deployment.yaml",
  dig(volumes["state"], "persistentVolumeClaim", "claimName"),
  "heimdall-agent-state",
  "state PVC"
)
expect_eq(
  "deployment.yaml",
  dig(volumes["enrollment-token"], "secret", "optional"),
  true,
  "enrollment secret optional"
)
expect_eq(
  "deployment.yaml",
  dig(volumes["enrollment-token"], "secret", "defaultMode"),
  0o400,
  "enrollment defaultMode"
)
expect_eq("deployment.yaml", dig(volumes["ca"], "secret", "defaultMode"), 0o440, "ca defaultMode")

policies = load_docs(File.join(ROOT, "networkpolicy.yaml"))
expect_true("networkpolicy.yaml", policies.length >= 4, "expected deny + allow policies")
kinds = policies.map { |doc| dig(doc, "kind") }.uniq
expect_eq("networkpolicy.yaml", kinds, ["NetworkPolicy"], "kinds")
names = policies.map { |doc| dig(doc, "metadata", "name") }
expect_true("networkpolicy.yaml", names.include?("default-deny-ingress"), "missing default-deny-ingress")
expect_true("networkpolicy.yaml", names.include?("default-deny-egress"), "missing default-deny-egress")
expect_true("networkpolicy.yaml", names.include?("allow-dns-egress"), "missing allow-dns-egress")
expect_true("networkpolicy.yaml", names.include?("allow-control-plane-egress"), "missing allow-control-plane-egress")

deny_ingress = policies.find { |doc| dig(doc, "metadata", "name") == "default-deny-ingress" }
expect_true("networkpolicy.yaml", dig(deny_ingress, "spec", "ingress").nil?, "deny ingress must stay empty")
deny_egress = policies.find { |doc| dig(doc, "metadata", "name") == "default-deny-egress" }
expect_true("networkpolicy.yaml", dig(deny_egress, "spec", "egress").nil?, "deny egress must stay empty")

# secrets.example.yaml is documentation only; ensure placeholders, not applyable live secrets.
example_path = File.join(ROOT, "secrets.example.yaml")
example_text = File.read(example_path)
expect_true("secrets.example.yaml", example_text.include?("REPLACE_WITH_OPERATOR_CA_PEM"), "missing CA placeholder")
expect_true(
  "secrets.example.yaml",
  example_text.include?("REPLACE_WITH_ONE_TIME_ENROLLMENT_TOKEN"),
  "missing token placeholder"
)
expect_true("secrets.example.yaml", !example_text.match?(/BEGIN PRIVATE KEY/), "must not embed private keys")

dockerfile = File.read(File.expand_path("../../../backend/Dockerfile.agent", ROOT))
expect_true("Dockerfile.agent", dockerfile.include?("ENTRYPOINT [\"/heimdall-agent\"]"), "agent entrypoint")
expect_true("Dockerfile.agent", dockerfile.include?("AS lab-ca"), "lab-ca target")
expect_true("Dockerfile.agent", dockerfile.include?("-tags demolab"), "lab-ca demolab tag")
expect_true("Dockerfile.agent", dockerfile.include?("ENTRYPOINT [\"/heimdall-lab-ca\"]"), "lab-ca entrypoint")
expect_true(
  "Dockerfile.agent",
  dockerfile.match?(/FROM scratch AS agent[\s\S]*heimdall-agent[\s\S]*ENTRYPOINT \["\/heimdall-agent"\]/),
  "default agent stage must not depend on lab-ca output"
)
expect_true(
  "Dockerfile.agent",
  !dockerfile.match?(/FROM scratch AS agent[\s\S]*heimdall-lab-ca/),
  "production agent image must not copy lab CA signer"
)

if ERRORS.empty?
  puts "ok: infrastructure/k8s/agent offline checks passed"
  exit 0
end

ERRORS.each { |err| warn "FAIL: #{err}" }
exit 1
