# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Stack

Svelte 5, Tailwind 4 and Vite in `_ui`, built into the Go program and served by `ada`, as in dataport and kafka-console.

## Users

Programmers who use the editor kod and want to work on the same files with others. They come here to make an account, sign in from kod, and say who may enter their rooms. They stay a minute, then go back to the editor. Administrators of a server set up sign-in and mail, and look at what is open.

## Product Purpose

Accounts for the rooms of kod, and the page that says what kod is. It works when somebody who got a link has an account and is in the room within minutes.

## Positioning

The files stay on the computer of the owner. What goes through the server is encrypted between the people in the room, and the key never reaches it. Anyone can run the whole server.

## Capabilities and Constraints

- Shared rooms need the editor. Nothing can be edited in the browser.
- The server never learns what a project is called, so a room only has an ID here.
- This server decides who may enter a room, and the kod of its owner what they may do in it. So nobody gets the right to write from a server.
- Friends are there to open rooms to them and to invite them. There are no profiles, feeds or messages.
- Each person can bring several AI agents of their own over MCP. There is no AI chat in kod.
- kod is at an early stage. The first release is 0.1.0 of January 2027, and its programs are not signed.
- The pages are in English.

## Brand Commitments

- The name kod, the logo in `_ui/public/favicon.svg`, and the look of the editor: its `Kod` theme in dark and light, Inter, and OpenMono for code.
- Plain words and short sentences.

## Evidence on Hand

Screenshots of the editor itself. No users, numbers or quotes: don't make any up.

## Product Principles

1. Say what the server sees, next to what it can't.
2. Get people back to the editor.
3. One form, one button, one thing at a time. No settings that kod has already.
