"use client";

const FEATURES = [
  { 
    icon: "link", 
    title: "Unified Endpoint", 
    desc: "Access all providers via a single standard API URL.", 
  },
  { 
    icon: "bolt", 
    title: "Easy Setup", 
    desc: "Get up and running in minutes with a single Docker command.", 
  },
  { 
    icon: "shield_with_heart", 
    title: "Model Fallback", 
    desc: "Automatically switch providers on failure or high latency.", 
  },
  { 
    icon: "monitoring", 
    title: "Usage Tracking", 
    desc: "Detailed analytics and cost monitoring across all models.", 
  },
  { 
    icon: "key", 
    title: "OAuth & API Keys", 
    desc: "Securely manage credentials in one vault.", 
  },
  { 
    icon: "cloud_sync", 
    title: "Cloud Sync", 
    desc: "Sync your configurations across devices instantly.", 
  },
  { 
    icon: "terminal", 
    title: "CLI Support", 
    desc: "Works with Claude Code, Codex, Cline, Cursor, and more.", 
  },
  { 
    icon: "dashboard", 
    title: "Dashboard", 
    desc: "Visual dashboard for real-time traffic analysis.", 
  },
];

// One brand color across the grid; accent only where the concept is
// genuinely semantic (fallback = resilience, vault = security).
const ACCENTS = {
  shield_with_heart: {
    border: "hover:border-emerald-500/40",
    bg: "hover:bg-emerald-500/5",
    iconBg: "bg-emerald-500/10",
    iconText: "text-emerald-500",
    titleHover: "group-hover:text-emerald-400",
  },
  key: {
    border: "hover:border-amber-500/40",
    bg: "hover:bg-amber-500/5",
    iconBg: "bg-amber-500/10",
    iconText: "text-amber-500",
    titleHover: "group-hover:text-amber-400",
  },
};
const BRAND = {
  border: "hover:border-brand-500/50",
  bg: "hover:bg-brand-500/5",
  iconBg: "bg-brand-500/10",
  iconText: "text-brand-400",
  titleHover: "group-hover:text-brand-300",
};

export default function Features() {
  return (
    <section className="py-24 px-6" id="features">
      <div className="max-w-7xl mx-auto">
        <div className="mb-16">
          <h2 className="text-3xl md:text-4xl font-bold mb-4">Powerful Features</h2>
          <p className="text-gray-400 max-w-xl text-lg">
            Everything you need to manage your AI infrastructure in one place, built for scale.
          </p>
        </div>
        
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
          {FEATURES.map((feature) => {
            const colors = ACCENTS[feature.icon] || BRAND;
            return (
              <div
                key={feature.title}
                className={`p-6 rounded-xl bg-[#1a1433] border border-[#3a2f27] ${colors.border} ${colors.bg} transition-all duration-300 group`}
              >
                <div className={`w-10 h-10 rounded-lg ${colors.iconBg} flex items-center justify-center mb-4 ${colors.iconText} group-hover:scale-110 transition-transform duration-300`}>
                  <span className="material-symbols-outlined">{feature.icon}</span>
                </div>
                <h3 className={`text-lg font-bold mb-2 ${colors.titleHover} transition-colors`}>
                  {feature.title}
                </h3>
                <p className="text-sm text-gray-400 leading-relaxed">{feature.desc}</p>
              </div>
            );
          })}
        </div>
      </div>
    </section>
  );
}

