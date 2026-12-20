// Standalone hardware linear-tap Gaussian blur shader for Metal.
// Kept separate from shader.metal so precompiled shader libraries (shaderlib.go,
// shaderlib_ios_gen.go) and effect libraries (e.g. plugins/glass) stay valid.

#include <metal_stdlib>
using namespace metal;

struct Pass {
	int2 origin; // down: the first pixel of the area read, in the frame
	int2 limit;	 // the last texel that may be read: in the frame for down
	int2 shift;	 // down: subtracted from frame pixels to read the source
	int2 dir;	 // blur: along rows (1, 0) or columns (0, 1)
	int down;	 // down: the size of the squares averaged
	int radius;	 // blur: how far it reaches each way
	float sigma; // blur: its standard deviation, 0 for none
	int mode;	 // 1: transparent beyond the area or the texels (gpu.PassClear)
};

struct PassVSOut {
	float4 pos [[position]];
};

vertex PassVSOut passVS(uint vid [[vertex_id]]) {
	float2 corner = float2(float(vid & 1u), float(vid >> 1u));
	PassVSOut o;
	o.pos = float4(corner * 2.0f - 1.0f, 0.0f, 1.0f);
	return o;
}

// blur blurs along a row or a column, clamping at its ends, or, for an
// image blurred (mode 1), transparent beyond them.
fragment float4 blur(PassVSOut v [[stage_in]], texture2d<float> src [[texture(0)]],
					 constant Pass &p [[buffer(0)]]) {
	int2 at = int2(v.pos.xy);
	int2 zero = int2(0);
	bool clearMode = (p.mode & 1) != 0;
	float4 c = src.read(uint2(clamp(at, zero, p.limit)));
	float sum = 1.0f;
	if (p.radius <= 0) {
		return c;
	}
	constexpr sampler linearSamp(coord::pixel, filter::linear, address::clamp_to_edge);
	float2 center = float2(at) + 0.5f;
	float2 dirF = float2(p.dir);
	bool hasSigma = p.sigma > 0.0f;
	float invTwoSigma2 = hasSigma ? -0.5f / (p.sigma * p.sigma) : 0.0f;
	float loWeight = 0.0f;
	float hiWeight = 0.0f;
	for (int o = 1; o <= p.radius; o += 2) {
		float w1 = hasSigma ? exp(float(o * o) * invTwoSigma2) : 1.0f;
		if (o + 1 <= p.radius) {
			float w2 = hasSigma ? exp(float((o + 1) * (o + 1)) * invTwoSigma2) : 1.0f;
			float wp = w1 + w2;
			float off = float(o) + (wp > 0.0f ? w2 / wp : 0.0f);
			sum += 2.0f * wp;

			int2 qp1 = at + p.dir * o;
			int2 qp2 = qp1 + p.dir;
			if (all(qp1 >= zero) && all(qp1 <= p.limit) && all(qp2 >= zero) && all(qp2 <= p.limit)) {
				c += src.sample(linearSamp, center + dirF * off) * wp;
			} else if (clearMode) {
				if (all(qp1 >= zero) && all(qp1 <= p.limit)) {
					c += src.read(uint2(qp1)) * w1;
				}
				if (all(qp2 >= zero) && all(qp2 <= p.limit)) {
					c += src.read(uint2(qp2)) * w2;
				}
			} else {
				if (all(qp1 >= zero) && all(qp1 <= p.limit)) {
					c += src.read(uint2(qp1)) * w1;
					hiWeight += w2;
				} else {
					hiWeight += wp;
				}
			}

			int2 qn1 = at - p.dir * o;
			int2 qn2 = qn1 - p.dir;
			if (all(qn1 >= zero) && all(qn1 <= p.limit) && all(qn2 >= zero) && all(qn2 <= p.limit)) {
				c += src.sample(linearSamp, center - dirF * off) * wp;
			} else if (clearMode) {
				if (all(qn1 >= zero) && all(qn1 <= p.limit)) {
					c += src.read(uint2(qn1)) * w1;
				}
				if (all(qn2 >= zero) && all(qn2 <= p.limit)) {
					c += src.read(uint2(qn2)) * w2;
				}
			} else {
				if (all(qn1 >= zero) && all(qn1 <= p.limit)) {
					c += src.read(uint2(qn1)) * w1;
					loWeight += w2;
				} else {
					loWeight += wp;
				}
			}
		} else {
			sum += 2.0f * w1;
			int2 qp = at + p.dir * o;
			if (all(qp >= zero) && all(qp <= p.limit)) {
				c += src.read(uint2(qp)) * w1;
			} else if (!clearMode) {
				hiWeight += w1;
			}
			int2 qn = at - p.dir * o;
			if (all(qn >= zero) && all(qn <= p.limit)) {
				c += src.read(uint2(qn)) * w1;
			} else if (!clearMode) {
				loWeight += w1;
			}
		}
	}
	if (!clearMode) {
		if (hiWeight > 0.0f) {
			c += src.read(uint2(clamp(at + p.dir * p.radius, zero, p.limit))) * hiWeight;
		}
		if (loWeight > 0.0f) {
			c += src.read(uint2(clamp(at - p.dir * p.radius, zero, p.limit))) * loWeight;
		}
	}
	return c / sum;
}
