// SPDX-License-Identifier: MIT
pragma solidity ^0.8.24;

import {Registry} from "../src/Registry.sol";

interface Vm {
    function startBroadcast() external;
    function stopBroadcast() external;
}

contract Deploy {
    Vm private constant VM = Vm(address(uint160(uint256(keccak256("hevm cheat code")))));

    function run() external {
        VM.startBroadcast();
        new Registry();
        VM.stopBroadcast();
    }
}
