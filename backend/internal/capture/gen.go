package capture

//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -cc clang-15 -strip llvm-strip-15 -target bpfel capture ../../bpf/cgroup_skb_egress.bpf.c
