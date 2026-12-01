package test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thought-machine/please/src/core"
)

var errRemoteTestFailed = errors.New("remotely executed command exited with 1")

// fakeRemoteClient is a RemoteClient whose Test method returns a canned result without writing any outputs
// into the test directory, which is what happens when the test outputs haven't been downloaded.
type fakeRemoteClient struct {
	core.RemoteClient
	err error
}

func (c fakeRemoteClient) Test(*core.BuildTarget, int) (*core.BuildMetadata, error) {
	return &core.BuildMetadata{}, c.err
}

// TestDoTestRemoteWithoutDownloadedOutputs checks how a remote test is judged when none of its outputs were
// downloaded. With --only_download_failed_test_outputs a passing test never has its test.results downloaded, so
// we mustn't report that as missing results; we should just report a single passing test case. A failing test
// must still be reported as a failure, and without the flag a missing results file is still an error. Coverage is
// still downloaded for passing tests, so it must still be parsed when the test results are skipped.
func TestDoTestRemoteWithoutDownloadedOutputs(t *testing.T) {
	for _, tc := range []struct {
		name               string
		onlyDownloadFailed bool
		needCoverage       bool
		remoteErr          error
		expectErrorType    string
		expectCoverage     bool
	}{
		{
			name:               "passing_test_with_missing_results_is_an_error_by_default",
			onlyDownloadFailed: false,
			needCoverage:       false,
			remoteErr:          nil,
			expectErrorType:    "MissingResults",
			expectCoverage:     false,
		},
		{
			name:               "passing_test_without_downloaded_outputs_succeeds",
			onlyDownloadFailed: true,
			needCoverage:       false,
			remoteErr:          nil,
			expectErrorType:    "",
			expectCoverage:     false,
		},
		{
			name:               "failing_test_still_fails",
			onlyDownloadFailed: true,
			needCoverage:       false,
			remoteErr:          errRemoteTestFailed,
			expectErrorType:    "TestFailed",
			expectCoverage:     false,
		},
		{
			name:               "passing_test_still_reports_downloaded_coverage",
			onlyDownloadFailed: true,
			needCoverage:       true,
			remoteErr:          nil,
			expectErrorType:    "",
			expectCoverage:     true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := core.NewDefaultBuildState()
			state.OnlyDownloadFailedTestOutputs = tc.onlyDownloadFailed
			state.NeedCoverage = tc.needCoverage
			state.RemoteClient = fakeRemoteClient{err: tc.remoteErr}

			target := core.NewBuildTarget(core.BuildLabel{PackageName: "src/test", Name: tc.name})
			target.Test = &core.TestFields{Timeout: time.Minute}
			target.StartTestSuite()

			// Only the coverage file is "downloaded" by the fake client, as for a passing test with skipped results.
			if tc.needCoverage {
				data, err := os.ReadFile(goCoverageFile)
				require.NoError(t, err)
				require.NoError(t, os.MkdirAll(target.TestDir(1), 0755))
				require.NoError(t, os.WriteFile(filepath.Join(target.TestDir(1), core.CoverageFile), data, 0644))
				t.Cleanup(func() { os.RemoveAll(target.TestDir(1)) })
			}

			suite, coverage := doTest(state, target, true, 1)

			assert.Equal(t, tc.expectCoverage, len(coverage.Files) > 0)
			require.Len(t, suite.TestCases, 1)
			require.Len(t, suite.TestCases[0].Executions, 1)
			execution := suite.TestCases[0].Executions[0]
			if tc.expectErrorType == "" {
				assert.Nil(t, execution.Error)
				assert.True(t, suite.TestCases.AllSucceeded())
				return
			}
			require.NotNil(t, execution.Error)
			assert.Equal(t, tc.expectErrorType, execution.Error.Type)
			assert.False(t, suite.TestCases.AllSucceeded())
		})
	}
}
