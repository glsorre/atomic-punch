# Troubleshooting

## "command not found" after installing

`~/.punch/bin` is not in your `PATH`. Add the line from [Install](../README.md#install) to your shell's startup
file and open a new terminal.

## A version that just came out is not offered

`punch` learns of new releases from a
list that is updated every 6 hours, and it checks that list at most once an hour. To
check right away, run `punch upgrade --refresh`.

## My platform is not supported

Intel Macs, Windows, and Linux without glibc, such as
Alpine, are not supported.

## I want to uninstall it

Delete `~/.punch`, which removes `punch` and every tool you
installed with it. That includes programs you installed with the `npm install -g` of a
`node` from `punch`. Then take the `PATH` line out of your startup file, and any for
`JAVA_HOME` or `DOTNET_ROOT`.
