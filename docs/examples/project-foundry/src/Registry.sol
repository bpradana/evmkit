// SPDX-License-Identifier: MIT
pragma solidity ^0.8.24;

contract Registry {
    error AlreadyRegistered(bytes32 hash);
    event HashRegistered(bytes32 indexed hash);
    mapping(bytes32 => bool) public registered;

    function register(bytes32 hash) external {
        if (registered[hash]) revert AlreadyRegistered(hash);
        registered[hash] = true;
        emit HashRegistered(hash);
    }
}
