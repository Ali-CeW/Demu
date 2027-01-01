// Package niimbot talks to NIIMBOT label printers over Bluetooth Low Energy or
// a Bluetooth serial port, and holds the printer manager of the application.
//
// Notice: the protocol knowledge (command numbers, packet layouts, the order of
// commands per printer family and the model table) comes from two projects
// under the MIT licence. This package is an independent implementation in Go.
//
//	niimbluelib, Copyright (c) 2024 MultiMote, https://github.com/MultiMote/niimbluelib
//	niimprint, Copyright (c) 2023 kjy00302, https://github.com/AndBondStyle/niimprint
//
// NIIMBOT is a trademark of its owner, who has no part in this software.
package niimbot
