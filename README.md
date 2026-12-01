# hoist

hoist connects only to servers whose host key is in `~/.ssh/known_hosts`.
To add a new server, connect to it with `ssh` once and check the key. After
a server is rebuilt, remove its old key first: `ssh-keygen -R <host>`.
