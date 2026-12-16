package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRenderDeploymentAddresses(t *testing.T) {
	raw := []byte(`{"transactions":[
		{"transactionType":"CREATE","contractName":"Vault","contractAddress":"0x1234567890123456789012345678901234567890"},
		{"transactionType":"CALL","contractName":"Vault","contractAddress":"0x1234567890123456789012345678901234567891"},
		{"transactionType":"CREATE2","contractName":"Vault","contractAddress":"0x1234567890123456789012345678901234567892"}
	]}`)

	addresses, err := deploymentAddresses(raw)
	if err != nil {
		t.Fatal(err)
	}

	if len(addresses) != 2 || addresses[0].name != "VAULT" || addresses[1].name != "VAULT_2" {
		t.Fatalf("addresses = %+v", addresses)
	}

	env, err := addressFile(devOptions{
		addresses: "addresses.env",
	}, "http://localhost:8545", addresses)
	if err != nil || !strings.Contains(string(env), "EVMKIT_VAULT_2=0x") {
		t.Fatalf("env file = %q, %v", env, err)
	}

	goFile, err := addressFile(devOptions{
		addresses: "addresses.go",
		goPackage: "deployment",
	}, "http://localhost:8545", addresses)
	if err != nil || !strings.Contains(string(goFile), "const Address_VAULT_2 = ") {
		t.Fatalf("Go file = %q, %v", goFile, err)
	}
}

func TestDevDeploysAndWatchesIfFoundryInstalled(t *testing.T) {
	for _, binary := range []string{"forge", "anvil"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip("install Foundry to run the deployment loop test")
		}
	}

	t.Chdir(t.TempDir())

	// Keep Foundry from discovering an enclosing project.
	if err := os.WriteFile("foundry.toml", []byte("[profile.default]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	const source = `// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
interface Vm {
    function startBroadcast() external;
    function stopBroadcast() external;
}
contract Vault {
    function version() external pure returns (uint256) { return 1; }
}
contract Deploy {
    Vm constant vm = Vm(address(uint160(uint256(keccak256("hevm cheat code")))));
    function run() external {
        vm.startBroadcast();
        new Vault();
        vm.stopBroadcast();
    }
}
`

	if err := os.Mkdir("script", 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile("script/Deploy.s.sol", []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- runDev(ctx, io.Discard, io.Discard, devOptions{
			script:    "script/Deploy.s.sol:Deploy",
			artifacts: "out",
			bindings:  "bindings",
			addresses: "deploy.env",
		}, nil)
	}()

	timer := time.NewTicker(100 * time.Millisecond)
	defer timer.Stop()

	for {
		select {
		case err := <-done:
			t.Fatalf("dev stopped before generating bindings: %v", err)
		case <-ctx.Done():
			t.Fatalf("dev did not generate bindings within one minute: %v", <-done)
		case <-timer.C:
			if _, err := os.Stat("bindings/vault/bindings.go"); err != nil {
				continue
			}

			data, err := os.ReadFile("deploy.env")
			if err != nil || !strings.Contains(string(data), "EVMKIT_VAULT=0x") {
				t.Errorf("deploy.env = %s, %v", data, err)
			}

			cancel()

			if err := <-done; err != nil {
				t.Fatal(err)
			}

			return
		}
	}
}
