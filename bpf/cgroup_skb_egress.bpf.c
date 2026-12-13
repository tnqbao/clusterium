// SPDX-License-Identifier: Apache-2.0
// Minimal standalone eBPF cgroup_skb/egress passive packet metadata capture.

typedef unsigned char __u8;
typedef unsigned short __u16;
typedef unsigned int __u32;
typedef unsigned long long __u64;

typedef __u16 __be16;
typedef __u32 __be32;

#define SEC(name) __attribute__((section(name), used))
#define __always_inline inline __attribute__((always_inline))

#define __uint(name, val) int(*name)[val]
#define __type(name, val) typeof(val) *name

#define BPF_MAP_TYPE_ARRAY 2
#define BPF_MAP_TYPE_PERCPU_ARRAY 6
#define BPF_MAP_TYPE_RINGBUF 27

#define ETH_P_IP 0x0800
#define ETH_P_IPV6 0x86DD

#define IPPROTO_HOPOPTS 0
#define IPPROTO_TCP 6
#define IPPROTO_UDP 17
#define IPPROTO_ROUTING 43
#define IPPROTO_FRAGMENT 44
#define IPPROTO_DSTOPTS 60

#define IP_FRAG_MASK 0x3FFF

#if __BYTE_ORDER__ == __ORDER_LITTLE_ENDIAN__
#define __bpf_ntohs(x) __builtin_bswap16(x)
#define __bpf_htons(x) __builtin_bswap16(x)
#else
#define __bpf_ntohs(x) (x)
#define __bpf_htons(x) (x)
#endif

struct __sk_buff {
	__u32 len;
	__u32 pkt_type;
	__u32 mark;
	__u32 queue_mapping;
	__u32 protocol;
	__u32 vlan_present;
	__u32 vlan_tci;
	__u32 vlan_proto;
	__u32 priority;
	__u32 ingress_ifindex;
	__u32 ifindex;
	__u32 tc_index;
	__u32 cb[5];
	__u32 hash;
	__u32 tc_classid;
	__u32 data;
	__u32 data_end;
	__u32 napi_id;
	__u32 family;
	__u32 remote_ip4;
	__u32 local_ip4;
	__u32 remote_ip6[4];
	__u32 local_ip6[4];
	__u32 remote_port;
	__u32 local_port;
	__u32 data_meta;
	__u64 tstamp;
	__u32 wire_len;
	__u32 gso_segs;
	__u64 sk;
	__u32 gso_size;
	__u8 tstamp_type;
	__u32 hwtstamp;
};

struct iphdr_min {
	__u8 ihl_version;
	__u8 tos;
	__be16 tot_len;
	__be16 id;
	__be16 frag_off;
	__u8 ttl;
	__u8 protocol;
	__u16 check;
	__u8 saddr[4];
	__u8 daddr[4];
};

struct ipv6hdr_min {
	__u8 version_prio;
	__u8 flow_lbl[3];
	__be16 payload_len;
	__u8 nexthdr;
	__u8 hop_limit;
	__u8 saddr[16];
	__u8 daddr[16];
};

struct ipv6_opt_hdr_min {
	__u8 nexthdr;
	__u8 hdrlen;
};

struct tcphdr_min {
	__be16 source;
	__be16 dest;
	__be32 seq;
	__be32 ack_seq;
	__u8 doff_res;
	__u8 flags;
};

struct udphdr_min {
	__be16 source;
	__be16 dest;
};

struct packet_event {
	__u64 cgroup_id;
	__u64 bytes;
	__u8 src_ip[16];
	__u8 dst_ip[16];
	__u16 src_port;
	__u16 dst_port;
	__u8 family;
	__u8 proto;
	__u8 tcp_flags;
	__u8 reserved;
};

static void *(*bpf_map_lookup_elem)(void *map, const void *key) = (void *)1;
static long (*bpf_skb_load_bytes)(const void *skb, __u32 offset, void *to, __u32 len) = (void *)26;
static __u64 (*bpf_skb_cgroup_id)(struct __sk_buff *skb) = (void *)79;
static void *(*bpf_ringbuf_reserve)(void *ringbuf, __u64 size, __u64 flags) = (void *)131;
static void (*bpf_ringbuf_submit)(void *data, __u64 flags) = (void *)132;

struct {
	__uint(type, BPF_MAP_TYPE_RINGBUF);
	__uint(max_entries, 256 * 1024);
} events SEC(".maps");

struct {
	__uint(type, BPF_MAP_TYPE_ARRAY);
	__uint(max_entries, 1);
	__type(key, __u32);
	__type(value, __u32);
} config_map SEC(".maps");

struct {
	__uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
	__uint(max_entries, 1);
	__type(key, __u32);
	__type(value, __u64);
} sample_counter SEC(".maps");

struct {
	__uint(type, BPF_MAP_TYPE_ARRAY);
	__uint(max_entries, 1);
	__type(key, __u32);
	__type(value, __u64);
} drop_counter SEC(".maps");

static __always_inline int should_sample(void)
{
	__u32 key = 0;
	__u32 *sample_n = bpf_map_lookup_elem(&config_map, &key);
	if (!sample_n || *sample_n <= 1)
		return 1;

	__u64 *cnt = bpf_map_lookup_elem(&sample_counter, &key);
	if (!cnt)
		return 1;

	__u64 cur = *cnt;
	*cnt = cur + 1;
	return (cur % *sample_n) == 0;
}

SEC("cgroup_skb/egress")
int cgroup_skb_egress(struct __sk_buff *skb)
{
	__u8 family = 0;
	__u8 proto = 0;
	__u32 l4_off = 0;
	__u8 src_ip[16] = {};
	__u8 dst_ip[16] = {};

	if (skb->protocol == __bpf_htons(ETH_P_IP)) {
		struct iphdr_min iph = {};
		if (bpf_skb_load_bytes(skb, 0, &iph, sizeof(iph)) < 0)
			return 1;

		__u8 ver = (iph.ihl_version >> 4) & 0x0F;
		__u8 ihl = iph.ihl_version & 0x0F;
		if (ver != 4 || ihl < 5)
			return 1;

		if ((__bpf_ntohs(iph.frag_off) & IP_FRAG_MASK) != 0)
			return 1;

		if (iph.protocol != IPPROTO_TCP && iph.protocol != IPPROTO_UDP)
			return 1;

		family = 4;
		proto = iph.protocol;
		l4_off = (__u32)ihl * 4;
		__builtin_memcpy(src_ip, iph.saddr, 4);
		__builtin_memcpy(dst_ip, iph.daddr, 4);
	} else if (skb->protocol == __bpf_htons(ETH_P_IPV6)) {
		struct ipv6hdr_min ip6h = {};
		if (bpf_skb_load_bytes(skb, 0, &ip6h, sizeof(ip6h)) < 0)
			return 1;

		if ((ip6h.version_prio & 0xF0) != 0x60)
			return 1;

		__u8 nexthdr = ip6h.nexthdr;
		__u32 off = sizeof(ip6h);

#pragma unroll
		for (int i = 0; i < 4; i++) {
			if (nexthdr == IPPROTO_TCP || nexthdr == IPPROTO_UDP)
				break;
			if (nexthdr == IPPROTO_FRAGMENT)
				return 1;
			if (nexthdr != IPPROTO_HOPOPTS &&
			    nexthdr != IPPROTO_ROUTING &&
			    nexthdr != IPPROTO_DSTOPTS)
				return 1;

			struct ipv6_opt_hdr_min opt = {};
			if (bpf_skb_load_bytes(skb, off, &opt, sizeof(opt)) < 0)
				return 1;
			nexthdr = opt.nexthdr;
			off += ((__u32)opt.hdrlen + 1) * 8;
		}

		if (nexthdr != IPPROTO_TCP && nexthdr != IPPROTO_UDP)
			return 1;

		family = 6;
		proto = nexthdr;
		l4_off = off;
		__builtin_memcpy(src_ip, ip6h.saddr, 16);
		__builtin_memcpy(dst_ip, ip6h.daddr, 16);
	} else {
		return 1;
	}

	__u16 src_port = 0;
	__u16 dst_port = 0;
	__u8 tcp_flags = 0;

	if (proto == IPPROTO_TCP) {
		struct tcphdr_min tcph = {};
		if (bpf_skb_load_bytes(skb, l4_off, &tcph, sizeof(tcph)) < 0)
			return 1;
		src_port = __bpf_ntohs(tcph.source);
		dst_port = __bpf_ntohs(tcph.dest);
		tcp_flags = tcph.flags;
	} else {
		struct udphdr_min udph = {};
		if (bpf_skb_load_bytes(skb, l4_off, &udph, sizeof(udph)) < 0)
			return 1;
		src_port = __bpf_ntohs(udph.source);
		dst_port = __bpf_ntohs(udph.dest);
	}

	if (!should_sample())
		return 1;

	struct packet_event *ev = bpf_ringbuf_reserve(&events, sizeof(*ev), 0);
	if (!ev) {
		__u32 dkey = 0;
		__u64 *drops = bpf_map_lookup_elem(&drop_counter, &dkey);
		if (drops)
			__sync_fetch_and_add(drops, 1);
		return 1;
	}

	__builtin_memset(ev, 0, sizeof(*ev));
	ev->cgroup_id = bpf_skb_cgroup_id(skb);
	ev->bytes = (__u64)skb->len;
	__builtin_memcpy(ev->src_ip, src_ip, 16);
	__builtin_memcpy(ev->dst_ip, dst_ip, 16);
	ev->src_port = src_port;
	ev->dst_port = dst_port;
	ev->family = family;
	ev->proto = proto;
	ev->tcp_flags = tcp_flags;
	ev->reserved = 0;

	bpf_ringbuf_submit(ev, 0);
	return 1;
}

char _license[] SEC("license") = "Dual BSD/GPL";
