package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"

	controlapi "github.com/moby/buildkit/api/services/control"
	"github.com/moby/buildkit/session"
	buildtypes "github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/jsonstream"
	mobyclient "github.com/moby/moby/client"
	"google.golang.org/protobuf/proto"
)

const dockerfileName = "Dockerfile"

type BuildRequest struct {
	Dockerfile string
	BuildArgs  map[string]string
	Labels     map[string]string
	Output     io.Writer
	Tag        string
}

func (c *Client) Build(ctx context.Context, request BuildRequest) (resultErr error) {
	contextArchive, err := buildContext(request.Dockerfile)
	if err != nil {
		return fmt.Errorf("create build context: %w", err)
	}

	// Registry metadata resolution requires a live session, including for public images.
	buildSession, err := session.NewSession(ctx, "")
	if err != nil {
		return fmt.Errorf("create BuildKit session: %w", err)
	}
	sessionCtx, cancelSession := context.WithCancel(ctx)
	sessionReady := make(chan error, 1)
	sessionDone := make(chan error, 1)
	go func() {
		sessionDone <- buildSession.Run(sessionCtx, func(
			ctx context.Context,
			protocol string,
			metadata map[string][]string,
		) (net.Conn, error) {
			// DialHijack uses the configured daemon transport; the URL supplies the HTTP host and path.
			connection, err := c.api.DialHijack(ctx, "http://docker/session", protocol, metadata)
			sessionReady <- err

			return connection, err
		})
	}()
	defer func() {
		cancelSession()
		if err := buildSession.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close BuildKit session: %w", err))
		}
		if err := <-sessionDone; resultErr == nil && err != nil && !errors.Is(err, context.Canceled) {
			resultErr = fmt.Errorf("run BuildKit session: %w", err)
		}
	}()
	select {
	case err := <-sessionReady:
		if err != nil {
			return fmt.Errorf("start BuildKit session: %w", err)
		}
	case <-ctx.Done():
		return fmt.Errorf("start BuildKit session: %w", ctx.Err())
	}

	build, err := c.api.ImageBuild(ctx, contextArchive, mobyclient.ImageBuildOptions{
		BuildArgs:  imageBuildArgs(request.BuildArgs),
		Dockerfile: dockerfileName,
		Labels:     imageBuildLabels(request.Labels),
		Remove:     true,
		SessionID:  buildSession.ID(),
		Tags:       []string{request.Tag},
		Version:    buildtypes.BuilderBuildKit,
	})
	if err != nil {
		return fmt.Errorf("build image %q with BuildKit: %w", request.Tag, err)
	}
	defer func() {
		_ = build.Body.Close()
	}()

	if err := displayBuildOutput(build.Body, buildOutput(request.Output)); err != nil {
		return fmt.Errorf("read image build output: %w", err)
	}

	return nil
}

func imageBuildArgs(arguments map[string]string) map[string]*string {
	buildArgs := make(map[string]*string, len(arguments))
	for name, value := range arguments {
		buildArgs[name] = &value
	}

	return buildArgs
}

func imageBuildLabels(labels map[string]string) map[string]string {
	if len(labels) == 0 {
		return nil
	}

	result := make(map[string]string, len(labels))
	maps.Copy(result, labels)

	return result
}

func buildContext(dockerfile string) (*bytes.Reader, error) {
	var contents bytes.Buffer
	archive := tar.NewWriter(&contents)
	if err := archive.WriteHeader(&tar.Header{
		Mode: 0o600,
		Name: dockerfileName,
		Size: int64(len(dockerfile)),
	}); err != nil {
		return nil, fmt.Errorf("write Dockerfile header: %w", err)
	}
	if _, err := archive.Write([]byte(dockerfile)); err != nil {
		return nil, fmt.Errorf("write Dockerfile: %w", err)
	}
	if err := archive.Close(); err != nil {
		return nil, fmt.Errorf("close build context: %w", err)
	}

	return bytes.NewReader(contents.Bytes()), nil
}

func buildOutput(output io.Writer) io.Writer {
	if output == nil {
		return io.Discard
	}

	return output
}

func displayBuildOutput(input io.Reader, output io.Writer) error {
	decoder := json.NewDecoder(input)
	vertexStates := make(map[string]string)
	for {
		var message jsonstream.Message
		if err := decoder.Decode(&message); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}

			return err
		}
		if message.Error != nil {
			return message.Error
		}
		if message.ID == "moby.buildkit.trace" {
			if err := displayBuildKitTrace(message.Aux, output, vertexStates); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(output, message.Stream); err != nil {
			return err
		}
	}
}

func displayBuildKitTrace(aux *json.RawMessage, output io.Writer, vertexStates map[string]string) error {
	if aux == nil {
		return errors.New("missing BuildKit trace payload")
	}
	var payload []byte
	if err := json.Unmarshal(*aux, &payload); err != nil {
		return fmt.Errorf("decode BuildKit trace payload: %w", err)
	}
	var status controlapi.StatusResponse
	if err := proto.Unmarshal(payload, &status); err != nil {
		return fmt.Errorf("decode BuildKit trace: %w", err)
	}
	for _, vertex := range status.Vertexes {
		state := buildKitVertexState(vertex)
		if state == "" || vertexStates[vertex.Digest] == state {
			continue
		}
		if _, err := fmt.Fprintf(output, "%s: %s\n", vertex.Name, state); err != nil {
			return err
		}
		vertexStates[vertex.Digest] = state
	}
	for _, log := range status.Logs {
		if _, err := output.Write(log.Msg); err != nil {
			return err
		}
	}
	for _, warning := range status.Warnings {
		if _, err := fmt.Fprintf(output, "warning: %s\n", warning.Short); err != nil {
			return err
		}
	}

	return nil
}

func buildKitVertexState(vertex *controlapi.Vertex) string {
	switch {
	case vertex.Error != "":
		return "ERROR: " + vertex.Error
	case vertex.Cached:
		return "CACHED"
	case vertex.Completed != nil:
		return "DONE"
	case vertex.Started != nil:
		return "RUNNING"
	default:
		return ""
	}
}
