package main

import (
	"context"
	"io"
	"os"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
)

func startContainer(tb testing.TB, cfg *container.Config, hostCfg *container.HostConfig, name string) (string, error) {
	tb.Helper()
	if testing.Short() {
		tb.Skip("Docker integration test")
	}
	c, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return "", err
	}
	defer c.Close()

	if isDarwin {
		addr, err := defaultRouteIP()
		if err != nil {
			return "", err
		}
		previous := localIP
		localIP = addr
		tb.Cleanup(func() { localIP = previous })
	} else {
		hostCfg.NetworkMode = "host"
	}

	ctx := context.Background()
	if _, _, err := c.ImageInspectWithRaw(ctx, cfg.Image); client.IsErrNotFound(err) {
		tb.Logf("pulling image %s", cfg.Image)
		body, err := c.ImagePull(ctx, cfg.Image, types.ImagePullOptions{})
		if err != nil {
			return "", err
		}
		defer body.Close()
		if _, err := io.Copy(io.Discard, body); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}

	container, err := c.ContainerCreate(context.Background(), cfg, hostCfg, nil, nil, name)
	if err != nil {
		return "", err
	}

	if err = c.ContainerStart(context.Background(), container.ID, types.ContainerStartOptions{}); err != nil {
		return "", err
	}

	response, err := c.ContainerAttach(context.Background(), container.ID, types.ContainerAttachOptions{
		Stdout: true,
		Stderr: true,
		Logs:   true,
	})
	if err != nil {
		return "", err
	}

	go func() {
		response.Reader.WriteTo(os.Stderr)
	}()

	return container.ID, nil
}

func cleanContainer(id string) error {
	c, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return err
	}
	defer c.Close()

	removeOpts := types.ContainerRemoveOptions{Force: true}
	return c.ContainerRemove(context.Background(), id, removeOpts)
}
