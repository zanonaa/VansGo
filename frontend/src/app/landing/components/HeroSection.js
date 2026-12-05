"use client";

import { useRouter } from "@/compat/navigation";

export default function HeroSection() {
  const router = useRouter();
  return (
    <section className="relative pt-32 pb-20 px-6 min-h-[90vh] flex flex-col items-center justify-center overflow-hidden">
      {/* Glow effect */}
      <div className="absolute top-0 left-1/2 -translate-x-1/2 w-[1000px] h-[500px] bg-[#007d9c]/10 rounded-full blur-[120px] pointer-events-none"></div>

      <div className="relative z-10 max-w-4xl w-full text-center flex flex-col items-center gap-8">
        {/* Badge */}
        <div className="hero-enter inline-flex items-center gap-2 rounded-full border border-[#3a2f27] bg-[#141121]/60 px-3 py-1 text-xs font-medium text-[#007d9c]">
          <span className="flex h-2 w-2 rounded-full bg-[#007d9c] animate-pulse"></span>
          Self-hosted · Open source
        </div>

        {/* Main heading */}
        <h1 className="hero-enter hero-enter-1 text-5xl md:text-7xl font-black leading-[1.1] tracking-tight text-balance">
          One Endpoint for <br className="hidden md:block" />
          <span className="text-[#007d9c] md:whitespace-nowrap">All AI Providers</span>
        </h1>

        {/* Description */}
        <p className="hero-enter hero-enter-2 text-lg md:text-xl text-gray-400 max-w-2xl mx-auto font-light">
          Self-hosted AI API gateway with a web dashboard for provider, model, key, and usage management.
        </p>

        {/* CTA Buttons */}
        <div className="hero-enter hero-enter-3 flex flex-wrap items-center justify-center gap-4 w-full">
          <button
            type="button"
            onClick={() => router.push("/dashboard")}
            className="h-12 px-8 rounded-lg bg-[#007d9c] hover:bg-[#00677f] text-white text-base font-bold transition-all shadow-[0_0_15px_rgba(0,125,156,0.35)] hover:shadow-[0_0_20px_rgba(0,125,156,0.5)] flex items-center gap-2 cursor-pointer"
          >
            <span className="material-symbols-outlined">rocket_launch</span>
            Get Started
          </button>
          <a
            href="https://github.com/zanonaa/VansGo"
            target="_blank"
            rel="noopener noreferrer"
            className="h-12 px-8 rounded-lg border border-[#3a2f27] bg-[#141121] hover:bg-[#3a2f27] text-white text-base font-bold transition-all flex items-center gap-2"
          >
            <span className="material-symbols-outlined">code</span>
            View on GitHub
          </a>
        </div>
      </div>

      {/* Product shot — real dashboard in a window frame */}
      <div className="hero-enter hero-enter-4 relative z-10 w-full max-w-5xl mx-auto mt-16">
        <div className="rounded-xl border border-white/10 bg-[#0f0d1a] shadow-[0_24px_80px_rgba(0,0,0,0.55)] overflow-hidden">
          {/* Window chrome */}
          <div className="flex items-center gap-3 px-4 h-9 border-b border-white/10 bg-[#141121]">
            <div className="flex gap-1.5">
              <span className="size-2.5 rounded-full bg-white/15"></span>
              <span className="size-2.5 rounded-full bg-white/15"></span>
              <span className="size-2.5 rounded-full bg-white/15"></span>
            </div>
            <div className="flex-1 flex justify-center min-w-0">
              <span className="inline-flex items-center gap-1.5 rounded-md bg-white/5 px-2.5 py-0.5 text-[11px] text-gray-400 font-mono truncate">
                <span className="material-symbols-outlined text-[12px] text-[#007d9c]">lock</span>
                ia.zanona.com.br/dashboard
              </span>
            </div>
            <div className="w-[52px] shrink-0"></div>
          </div>
          <img
            src="/dashboard-shot.webp"
            alt="VansGo dashboard showing usage analytics across AI providers"
            width={1440}
            height={900}
            className="block w-full h-auto"
            loading="eager"
          />
        </div>
      </div>
    </section>
  );
}
