package dockerimages_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

type shellTarget struct {
	DependsOn []string `yaml:"dependson"`
	Spec      struct {
		Command   string `yaml:"command"`
		ChangedIf struct {
			Spec struct {
				Files []string `yaml:"files"`
			} `yaml:"spec"`
		} `yaml:"changedif"`
	} `yaml:"spec"`
}

func agentVersionTargets(t *testing.T) map[string]shellTarget {
	t.Helper()
	manifest, err := os.ReadFile(filepath.Join(repoRoot(t), "updatecli/updatecli.d/update-docker-images/update.yaml"))
	require.NoError(t, err)
	_, targetsYAML, found := strings.Cut(string(manifest), "\ntargets:\n")
	require.True(t, found)
	var targets map[string]shellTarget
	require.NoError(t, yaml.Unmarshal([]byte(targetsYAML), &targets))
	require.NotEmpty(t, targets["suseObservabilityAgentChartVersion"].Spec.Command)
	return targets
}

func TestAgentChartVersion(t *testing.T) {
	const chartDir = "stable/suse-observability-agent"
	const chartFile = chartDir + "/Chart.yaml"
	const valuesFile = chartDir + "/values.yaml"
	const crdFile = chartDir + "/files/crds/example.yaml"
	const readmeFile = chartDir + "/README.md"
	targets := agentVersionTargets(t)
	versionTarget := targets["suseObservabilityAgentChartVersion"]
	require.Contains(t, versionTarget.DependsOn, "target#normalizeSuseObservabilityAgentTags")
	require.Contains(t, versionTarget.Spec.ChangedIf.Spec.Files, chartFile)
	require.Contains(t, versionTarget.Spec.ChangedIf.Spec.Files, readmeFile)

	for _, tc := range []struct {
		name          string
		version       string
		changeFile    string
		before, after string
		workingBump   string
		wantVersion   string
	}{
		{name: "unchanged", wantVersion: "1.9.9"},
		{name: "values", changeFile: valuesFile, before: `"old"`, after: "10000e90", wantVersion: "1.9.10"},
		{name: "chart metadata", changeFile: chartFile, before: "Test agent", after: "Updated agent", wantVersion: "1.9.10"},
		{name: "dependency version", changeFile: chartFile, before: `"0.1.0"`, after: `"0.2.0"`, wantVersion: "1.9.10"},
		{name: "CRD only", changeFile: crdFile, before: "Old", after: "New", wantVersion: "1.9.10"},
		{name: "already bumped", changeFile: valuesFile, before: `"old"`, after: `"new"`, workingBump: "1.9.10", wantVersion: "1.9.10"},
		{name: "over bumped", changeFile: valuesFile, before: `"old"`, after: `"new"`, workingBump: "1.9.11", wantVersion: "1.9.10"},
		{name: "version only", workingBump: "1.9.11", wantVersion: "1.9.9"},
		{name: "platform only", changeFile: "stable/suse-observability/values.yaml", before: "old", after: "new", wantVersion: "1.9.9"},
		{name: "README only", changeFile: readmeFile, before: "Test agent", after: "Updated agent", wantVersion: "1.9.9"},
		{name: "quoted base version", version: `"1.9.9"`, wantVersion: "1.9.9"},
		{name: "quoted base with changes", version: `'1.9.9'`, changeFile: valuesFile, before: `"old"`, after: `"new"`, wantVersion: "1.9.10"},
		{name: "base version with comment", version: "1.9.9 # agent / chart & version", wantVersion: "1.9.9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, content string) {
				t.Helper()
				path := filepath.Join(dir, name)
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
				require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
			}
			read := func(name string) string {
				t.Helper()
				data, err := os.ReadFile(filepath.Join(dir, name))
				require.NoError(t, err)
				return string(data)
			}
			run := func(command string, args ...string) string {
				t.Helper()
				cmd := exec.Command(command, args...)
				cmd.Dir = dir
				output, err := cmd.CombinedOutput()
				require.NoError(t, err, "%s", output)
				return string(output)
			}
			version := tc.version
			if version == "" {
				version = "1.9.9"
			}
			baseChart := "apiVersion: v2\nname: suse-observability-agent\nversion: " + version + `
description: Test agent
dependencies:
- name: example
  repository: https://charts.example.test
  version: "0.1.0"
`
			baseValues := "image:\n  tag: \"old\"\n"
			write(chartFile, baseChart)
			write(valuesFile, baseValues)
			write(crdFile, "kind: Old\n")
			write("stable/suse-observability/values.yaml", "image: old\n")
			write(chartDir+"/README.md.gotmpl", "{{ template \"chart.header\" . }}\n{{ template \"chart.description\" . }}\nCurrent chart version is `{{ template \"chart.version\" . }}`\n{{ template \"chart.valuesTable\" . }}\n")
			for _, script := range []string{
				"scripts/bump-chart-version/bump_chart_version.py",
				"scripts/ci/quote_image_tags.sh",
			} {
				data, err := os.ReadFile(filepath.Join(repoRoot(t), script))
				require.NoError(t, err)
				write(script, string(data))
			}
			run("helm-docs", "--chart-search-root", chartDir)
			baseReadme := read(readmeFile)
			run("git", "init", "--initial-branch=master")
			run("git", "config", "user.name", "Updatecli test")
			run("git", "config", "user.email", "updatecli@example.test")
			run("git", "config", "commit.gpgsign", "false")
			run("git", "config", "core.hooksPath", "/dev/null")
			run("git", "add", ".")
			run("git", "commit", "-m", "Base chart")
			// Use a non-master target to check the manifest's configured base ref.
			run("git", "update-ref", "refs/remotes/origin/release/test", "HEAD")
			run("git", "switch", "-c", "updatecli-release-test-docker-images")
			if tc.changeFile != "" {
				content := read(tc.changeFile)
				require.Contains(t, content, tc.before)
				write(tc.changeFile, strings.Replace(content, tc.before, tc.after, 1))
			}
			if tc.workingBump != "" {
				write(chartFile, strings.Replace(read(chartFile), "version: "+version+"\n", "version: "+tc.workingBump+"\n", 1))
				run("helm-docs", "--chart-search-root", chartDir)
				run("git", "add", ".")
				run("git", "commit", "-m", "Previous updater run")
			}
			apply := func() {
				t.Helper()
				for _, target := range []string{"normalizeSuseObservabilityAgentTags", "suseObservabilityAgentChartVersion"} {
					command := strings.ReplaceAll(targets[target].Spec.Command, "{{ requiredEnv .scm.branchEnv }}", "release/test")
					run("sh", "-c", command)
				}
			}
			apply()
			var chart struct {
				Version string `yaml:"version"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(read(chartFile)), &chart))
			require.Equal(t, tc.wantVersion, chart.Version)
			require.Contains(t, read(readmeFile), "Current chart version is `"+tc.wantVersion+"`")
			if tc.changeFile != "" {
				require.Contains(t, read(tc.changeFile), tc.after)
			}
			if tc.after == "10000e90" {
				require.Contains(t, read(valuesFile), `"10000e90"`)
				require.Contains(t, read(readmeFile), "10000e90")
				require.NotContains(t, read(readmeFile), "1e+")
			}
			if tc.name == "version only" {
				require.Equal(t, baseChart, read(chartFile))
				require.Equal(t, baseReadme, read(readmeFile))
			}
			firstChart, firstReadme := read(chartFile), read(readmeFile)
			run("git", "add", ".")
			run("git", "commit", "--allow-empty", "-m", "First updater result")
			apply()
			require.Equal(t, firstChart, read(chartFile))
			require.Equal(t, firstReadme, read(readmeFile))
			run("git", "diff", "--exit-code", "HEAD")

			if tc.name == "values" {
				// A later image change still needs fresh docs at the same chart version.
				write(valuesFile, "image:\n  tag: \"later\"\n")
				apply()
				require.Equal(t, firstChart, read(chartFile))
				require.Contains(t, read(readmeFile), "later")
				// If the image change disappears, discard the old generated bump too.
				write(valuesFile, baseValues)
				apply()
				require.Equal(t, baseChart, read(chartFile))
				require.Equal(t, baseReadme, read(readmeFile))

				// A moving target branch supplies the next base version.
				run("git", "add", ".")
				run("git", "commit", "-m", "Inputs returned to base")
				run("git", "switch", "-c", "advance-base", "origin/release/test")
				write(chartFile, strings.Replace(baseChart, "version: 1.9.9\n", "version: 1.10.0\n", 1))
				run("helm-docs", "--chart-search-root", chartDir)
				run("git", "add", ".")
				run("git", "commit", "-m", "Target branch advanced")
				run("git", "update-ref", "refs/remotes/origin/release/test", "HEAD")
				run("git", "switch", "updatecli-release-test-docker-images")
				write(valuesFile, "image:\n  tag: \"later\"\n")
				apply()
				require.Contains(t, read(chartFile), "version: 1.10.1\n")
				require.Contains(t, read(readmeFile), "Current chart version is `1.10.1`")
			}
		})
	}
}
