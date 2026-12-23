Packages of the example plugins, built and signed by `tools/build-plugins.sh`. The script makes its own
development key pair here (`dev-key.key`, `dev-key.pub`); neither the keys nor the packages are committed.

The Docker image copies this folder as its demo marketplace; without a build it stays empty.
