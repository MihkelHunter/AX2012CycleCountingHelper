go build -ldflags="-s -w" -o build/CycleCountingHelper.exe
upx --best --lzma build/CycleCountingHelper.exe