package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	controlapi "github.com/moby/buildkit/api/services/control"
	"github.com/moby/moby/api/types/jsonstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	buildTestDockerfile = "FROM scratch\n"
	buildTestImage      = "example/build:latest"
)

func TestBuildSelectsBuildKit(t *testing.T) {
	var output bytes.Buffer
	client := newBuildTestClient(t, func(response http.ResponseWriter, request *http.Request) {
		assert.Equal(t, http.MethodPost, request.Method)
		assertDockerAPIPath(t, request, "/build")
		assert.Equal(t, "2", request.URL.Query().Get("version"))
		assert.Equal(t, []string{buildTestImage}, request.URL.Query()["t"])
		assert.Equal(t, dockerfileName, request.URL.Query().Get("dockerfile"))
		archive := tar.NewReader(request.Body)
		header, err := archive.Next()
		if !assert.NoError(t, err) {
			return
		}
		assert.Equal(t, dockerfileName, header.Name)
		contents, err := io.ReadAll(archive)
		assert.NoError(t, err)
		assert.Equal(t, buildTestDockerfile, string(contents))
		writeImageTestResponse(t, response, jsonstream.Message{Stream: "exported image\n"})
	})

	err := client.Build(t.Context(), BuildRequest{
		Dockerfile: buildTestDockerfile,
		Tag:        buildTestImage,
		Output:     &output,
	})

	require.NoError(t, err)
	assert.Equal(t, "exported image\n", output.String())
}

func TestBuildReturnsBuildKitError(t *testing.T) {
	client := newBuildTestClient(t, func(response http.ResponseWriter, _ *http.Request) {
		response.WriteHeader(http.StatusInternalServerError)
		writeImageTestResponse(t, response, map[string]string{"message": "BuildKit is disabled"})
	})

	err := client.Build(t.Context(), BuildRequest{Dockerfile: buildTestDockerfile, Tag: buildTestImage})

	require.ErrorContains(t, err, "with BuildKit")
	assert.ErrorContains(t, err, "BuildKit is disabled")
}

func TestBuildReturnsSessionConnectionError(t *testing.T) {
	client := newImageTestClient(t, func(response http.ResponseWriter, request *http.Request) {
		assertDockerAPIPath(t, request, "/session")
		response.WriteHeader(http.StatusInternalServerError)
		writeImageTestResponse(t, response, map[string]string{"message": "session unavailable"})
	})

	err := client.Build(t.Context(), BuildRequest{Dockerfile: buildTestDockerfile, Tag: buildTestImage})

	require.ErrorContains(t, err, "start BuildKit session")
	assert.ErrorContains(t, err, "session unavailable")
}

func TestBuildClosesSessionOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := newBuildTestClient(t, func(_ http.ResponseWriter, request *http.Request) {
		_, err := io.Copy(io.Discard, request.Body)
		assert.NoError(t, err)
		cancel()
		<-request.Context().Done()
	})

	err := client.Build(ctx, BuildRequest{Dockerfile: buildTestDockerfile, Tag: buildTestImage})

	require.ErrorIs(t, err, context.Canceled)
}

func newBuildTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	sessionIDs := make(chan string, 1)
	sessionClosed := make(chan struct{})
	client := newImageTestClient(t, func(response http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, "/session") {
			sessionIDs <- request.Header.Get("X-Docker-Expose-Session-Uuid")
			serveBuildTestSession(t, response, request, sessionClosed)

			return
		}
		id := request.URL.Query().Get("session")
		if !assert.NotEmpty(t, id) {
			http.Error(response, "no active sessions", http.StatusBadRequest)

			return
		}
		select {
		case sessionID := <-sessionIDs:
			assert.Equal(t, sessionID, id)
		case <-request.Context().Done():
			return
		}
		handler(response, request)
	})

	return client
}

func serveBuildTestSession(
	t *testing.T,
	response http.ResponseWriter,
	request *http.Request,
	closed chan struct{},
) {
	t.Helper()
	defer close(closed)
	assert.Equal(t, http.MethodPost, request.Method)
	assert.Equal(t, "h2c", request.Header.Get("Upgrade"))
	hijacker, ok := response.(http.Hijacker)
	if !assert.True(t, ok) {
		return
	}
	connection, buffered, err := hijacker.Hijack()
	//nolint:testifylint
	if !assert.NoError(t, err) {
		return
	}
	defer func() { _ = connection.Close() }()
	t.Cleanup(func() {
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			_ = connection.Close()
			<-closed
			t.Error("BuildKit session was not closed")
		}
	})
	_, err = buffered.WriteString("HTTP/1.1 101 Switching Protocols\r\n" +
		"Connection: Upgrade\r\nUpgrade: h2c\r\n\r\n")
	if !assert.NoError(t, err) || !assert.NoError(t, buffered.Flush()) {
		return
	}
	_, err = io.Copy(io.Discard, connection)
	assert.NoError(t, err)
}

func TestBuildContextContainsDockerfile(t *testing.T) {
	buildContext, err := buildContext(buildTestDockerfile)

	require.NoError(t, err)
	archive := tar.NewReader(buildContext)
	header, err := archive.Next()
	require.NoError(t, err)
	assert.Equal(t, dockerfileName, header.Name)
	assert.Equal(t, int64(0o600), header.Mode)

	dockerfile, err := io.ReadAll(archive)
	require.NoError(t, err)
	assert.Equal(t, buildTestDockerfile, string(dockerfile))

	_, err = archive.Next()
	assert.ErrorIs(t, err, io.EOF)
}

func TestDisplayBuildOutputWritesBuildStream(t *testing.T) {
	input := bytes.NewBufferString("{\"stream\":\"Step 1\\n\"}\n{\"stream\":\"Done\\n\"}\n")
	var output bytes.Buffer

	err := displayBuildOutput(input, &output)

	require.NoError(t, err)
	assert.Equal(t, "Step 1\nDone\n", output.String())
}

func TestDisplayBuildOutputWritesBuildKitProgress(t *testing.T) {
	const installVertex = "install"

	timestamp := timestamppb.Now()
	started := &controlapi.StatusResponse{Vertexes: []*controlapi.Vertex{
		{Digest: installVertex, Name: "RUN npm install", Started: timestamp},
		{Digest: "queued", Name: "queued"},
	}}
	completed := &controlapi.StatusResponse{
		Vertexes: []*controlapi.Vertex{
			{Digest: installVertex, Name: "RUN npm install", Started: timestamp, Completed: timestamp},
			{Digest: "cached", Name: "load base image", Cached: true},
		},
		Logs: []*controlapi.VertexLog{
			{Vertex: installVertex, Stream: 1, Msg: []byte("downloaded package\n")},
			{Vertex: installVertex, Stream: 2, Msg: []byte("package notice\n")},
		},
		Warnings: []*controlapi.VertexWarning{{Short: []byte("build warning")}},
	}
	input := buildKitTraceInput(t, started, started, completed)
	var output bytes.Buffer

	err := displayBuildOutput(input, &output)

	require.NoError(t, err)
	assert.Equal(t, "RUN npm install: RUNNING\nRUN npm install: DONE\n"+
		"load base image: CACHED\ndownloaded package\npackage notice\nwarning: build warning\n", output.String())
}

func TestDisplayBuildOutputReturnsBuildFailure(t *testing.T) {
	input := buildKitTraceInput(t, &controlapi.StatusResponse{Vertexes: []*controlapi.Vertex{
		{Digest: "failed", Name: "RUN false", Error: "exit code 1"},
	}})
	require.NoError(t, json.NewEncoder(input).Encode(jsonstream.Message{
		Error: &jsonstream.Error{Message: "process failed: exit code 1"},
	}))
	var output bytes.Buffer

	err := displayBuildOutput(input, &output)

	require.EqualError(t, err, "process failed: exit code 1")
	assert.Equal(t, "RUN false: ERROR: exit code 1\n", output.String())
}

func TestDisplayBuildOutputRejectsInvalidMessages(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		{name: "invalid JSON", input: "{", want: "unexpected EOF"},
		{name: "missing trace", input: `{"id":"moby.buildkit.trace"}`, want: "missing BuildKit trace payload"},
		{
			name:  "invalid base64",
			input: `{"id":"moby.buildkit.trace","aux":"!"}`,
			want:  "decode BuildKit trace payload",
		},
		{name: "invalid protobuf", input: `{"id":"moby.buildkit.trace","aux":"/w=="}`, want: "decode BuildKit trace"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := displayBuildOutput(strings.NewReader(testCase.input), io.Discard)

			require.ErrorContains(t, err, testCase.want)
		})
	}
}

func TestDisplayBuildOutputReturnsInputError(t *testing.T) {
	err := displayBuildOutput(iotest.ErrReader(io.ErrUnexpectedEOF), io.Discard)

	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
}

func TestDisplayBuildOutputReturnsWriterError(t *testing.T) {
	testCases := []struct {
		status *controlapi.StatusResponse
		name   string
	}{
		{
			name: "vertex",
			status: &controlapi.StatusResponse{
				Vertexes: []*controlapi.Vertex{{Name: "step", Cached: true}},
			},
		},
		{
			name: "log",
			status: &controlapi.StatusResponse{
				Logs: []*controlapi.VertexLog{{Msg: []byte("log")}},
			},
		},
		{
			name: "warning",
			status: &controlapi.StatusResponse{
				Warnings: []*controlapi.VertexWarning{{Short: []byte("warning")}},
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			input := buildKitTraceInput(t, testCase.status)

			err := displayBuildOutput(input, failingBuildWriter{})

			require.ErrorIs(t, err, io.ErrClosedPipe)
		})
	}
}

type failingBuildWriter struct{}

func (failingBuildWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func buildKitTraceInput(t *testing.T, statuses ...*controlapi.StatusResponse) *bytes.Buffer {
	t.Helper()
	var input bytes.Buffer
	for _, status := range statuses {
		payload, err := proto.Marshal(status)
		require.NoError(t, err)
		encoded, err := json.Marshal(payload)
		require.NoError(t, err)
		aux := json.RawMessage(encoded)
		require.NoError(t, json.NewEncoder(&input).Encode(jsonstream.Message{ID: "moby.buildkit.trace", Aux: &aux}))
	}

	return &input
}

func TestImageBuildArgs(t *testing.T) {
	arguments := map[string]string{
		"BASE_IMAGE": "example/image:1.0",
	}

	buildArgs := imageBuildArgs(arguments)

	assert.Equal(t, "example/image:1.0", *buildArgs["BASE_IMAGE"])
}

func TestImageBuildLabelsCopiesValues(t *testing.T) {
	labels := map[string]string{"io.gondon.managed": "true"}

	buildLabels := imageBuildLabels(labels)
	labels["io.gondon.managed"] = "false"

	assert.Equal(t, map[string]string{"io.gondon.managed": "true"}, buildLabels)
}
