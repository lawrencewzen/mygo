// Standalone hardware linear-tap Gaussian blur pixel shader for Direct3D 11.
// Kept separate from shader.hlsl so precompiled main shaders (shaders.go) and
// effect shaders (e.g. plugins/glass) stay valid without recompilation.

SamplerState samp : register(s0);

cbuffer PassConstants : register(b1) {
	int2 passOrigin; // down: the first pixel of the area read, in the frame
	int2 passLimit;	 // the last texel that may be read: in the frame for down
	int2 passShift;	 // down: subtracted from frame pixels to read the source
	int2 passDir;	 // blur: along rows (1, 0) or columns (0, 1)
	int passDown;	 // down: the size of the squares averaged
	int passRadius;	 // blur: how far it reaches each way
	float passSigma; // blur: its standard deviation, 0 for none
	int passMode;	 // 1: transparent beyond the area or the texels (gpu.PassClear)
};

Texture2D passSrc : register(t4);

// blur blurs along a row or a column, clamping at its ends, or, for an
// image blurred (mode 1), transparent beyond them.
float4 blurps(float4 pos : SV_Position) : SV_Target {
	int2 at = int2(pos.xy);
	int2 zero = int2(0, 0);
	bool clearMode = (passMode & 1) != 0;
	float4 c = passSrc.Load(int3(clamp(at, zero, passLimit), 0));
	float sum = 1.0;
	if (passRadius <= 0) {
		return c;
	}
	uint tw, th;
	passSrc.GetDimensions(tw, th);
	float2 invSize = 1.0 / float2(float(tw), float(th));
	float2 center = float2(at) + 0.5;
	float2 dirF = float2(passDir);
	bool hasSigma = passSigma > 0.0;
	float invTwoSigma2 = hasSigma ? -0.5 / (passSigma * passSigma) : 0.0;
	float loWeight = 0.0;
	float hiWeight = 0.0;
	for (int o = 1; o <= passRadius; o += 2) {
		float w1 = hasSigma ? exp(float(o * o) * invTwoSigma2) : 1.0;
		if (o + 1 <= passRadius) {
			float w2 = hasSigma ? exp(float((o + 1) * (o + 1)) * invTwoSigma2) : 1.0;
			float wp = w1 + w2;
			float off = float(o) + (wp > 0.0 ? w2 / wp : 0.0);
			sum += 2.0 * wp;

			int2 qp1 = at + passDir * o;
			int2 qp2 = qp1 + passDir;
			if (all(qp1 >= zero) && all(qp1 <= passLimit) && all(qp2 >= zero) && all(qp2 <= passLimit)) {
				c += passSrc.SampleLevel(samp, (center + dirF * off) * invSize, 0) * wp;
			} else if (clearMode) {
				if (all(qp1 >= zero) && all(qp1 <= passLimit)) {
					c += passSrc.Load(int3(qp1, 0)) * w1;
				}
				if (all(qp2 >= zero) && all(qp2 <= passLimit)) {
					c += passSrc.Load(int3(qp2, 0)) * w2;
				}
			} else {
				if (all(qp1 >= zero) && all(qp1 <= passLimit)) {
					c += passSrc.Load(int3(qp1, 0)) * w1;
					hiWeight += w2;
				} else {
					hiWeight += wp;
				}
			}

			int2 qn1 = at - passDir * o;
			int2 qn2 = qn1 - passDir;
			if (all(qn1 >= zero) && all(qn1 <= passLimit) && all(qn2 >= zero) && all(qn2 <= passLimit)) {
				c += passSrc.SampleLevel(samp, (center - dirF * off) * invSize, 0) * wp;
			} else if (clearMode) {
				if (all(qn1 >= zero) && all(qn1 <= passLimit)) {
					c += passSrc.Load(int3(qn1, 0)) * w1;
				}
				if (all(qn2 >= zero) && all(qn2 <= passLimit)) {
					c += passSrc.Load(int3(qn2, 0)) * w2;
				}
			} else {
				if (all(qn1 >= zero) && all(qn1 <= passLimit)) {
					c += passSrc.Load(int3(qn1, 0)) * w1;
					loWeight += w2;
				} else {
					loWeight += wp;
				}
			}
		} else {
			sum += 2.0 * w1;
			int2 qp = at + passDir * o;
			if (all(qp >= zero) && all(qp <= passLimit)) {
				c += passSrc.Load(int3(qp, 0)) * w1;
			} else if (!clearMode) {
				hiWeight += w1;
			}
			int2 qn = at - passDir * o;
			if (all(qn >= zero) && all(qn <= passLimit)) {
				c += passSrc.Load(int3(qn, 0)) * w1;
			} else if (!clearMode) {
				loWeight += w1;
			}
		}
	}
	if (!clearMode) {
		if (hiWeight > 0.0) {
			c += passSrc.Load(int3(clamp(at + passDir * passRadius, zero, passLimit), 0)) * hiWeight;
		}
		if (loWeight > 0.0) {
			c += passSrc.Load(int3(clamp(at - passDir * passRadius, zero, passLimit), 0)) * loWeight;
		}
	}
	return c / sum;
}
