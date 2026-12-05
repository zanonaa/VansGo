"use client";

import Link from "@/compat/link";

export default function Footer() {
  const year = new Date().getFullYear();
  return (
    <footer className="border-t border-[#3a2f27] bg-[#0f0d1a] pt-16 pb-8 px-6">
      <div className="max-w-7xl mx-auto">
        <div className="grid grid-cols-2 md:grid-cols-4 lg:grid-cols-5 gap-8 mb-16">
          {/* Brand */}
          <div className="col-span-2 lg:col-span-2">
            <div className="flex items-center gap-3 mb-6">
              <img src="/vansgo-logo.webp" alt="" width="40" height="40" className="size-10 rounded-xl object-contain" />
              <h3 className="text-white text-lg font-bold">VansGo</h3>
            </div>
            <p className="text-gray-500 text-sm max-w-xs mb-6">
              The unified endpoint for AI generation. Connect, route, and manage your AI providers with ease.
            </p>
            <div className="flex gap-4">
              <a className="text-gray-400 hover:text-white transition-colors p-2 -m-2" href="https://github.com/zanonaa/VansGo" target="_blank" rel="noopener noreferrer">
                <span className="material-symbols-outlined">code</span>
              </a>
            </div>
          </div>
          
          {/* Product */}
          <div className="flex flex-col gap-2 md:gap-4">
            <h4 className="font-bold text-white">Product</h4>
            <a className="text-gray-400 hover:text-[#007d9c] text-sm transition-colors py-3 sm:py-0" href="#features">Features</a>
            <Link className="text-gray-400 hover:text-[#007d9c] text-sm transition-colors py-3 sm:py-0" href="/dashboard">Dashboard</Link>
            <a className="text-gray-400 hover:text-[#007d9c] text-sm transition-colors py-3 sm:py-0" href="https://github.com/zanonaa/VansGo/releases" target="_blank" rel="noopener noreferrer">Changelog</a>
          </div>
          
          {/* Resources */}
          <div className="flex flex-col gap-2 md:gap-4">
            <h4 className="font-bold text-white">Resources</h4>
            <a className="text-gray-400 hover:text-[#007d9c] text-sm transition-colors py-3 sm:py-0" href="https://github.com/zanonaa/VansGo#readme" target="_blank" rel="noopener noreferrer">Documentation</a>
            <a className="text-gray-400 hover:text-[#007d9c] text-sm transition-colors py-3 sm:py-0" href="https://github.com/zanonaa/VansGo" target="_blank" rel="noopener noreferrer">GitHub</a>
            <a className="text-gray-400 hover:text-[#007d9c] text-sm transition-colors py-3 sm:py-0" href="https://github.com/zanonaa/VansGo/releases" target="_blank" rel="noopener noreferrer">Releases</a>
          </div>
          
          {/* Legal */}
          <div className="flex flex-col gap-2 md:gap-4">
            <h4 className="font-bold text-white">Legal</h4>
            <a className="text-gray-400 hover:text-[#007d9c] text-sm transition-colors py-3 sm:py-0" href="https://github.com/zanonaa/VansGo/blob/main/LICENSE" target="_blank" rel="noopener noreferrer">MIT License</a>
          </div>
        </div>
        
        {/* Bottom */}
        <div className="border-t border-[#3a2f27] pt-8 flex flex-col md:flex-row justify-between items-center gap-4">
          <p className="text-gray-400 text-sm">&copy; {year} VansGo. All rights reserved.</p>
          <div className="flex gap-2 sm:gap-6">
            <a className="text-gray-400 hover:text-white text-sm transition-colors py-2 sm:py-0 px-2 sm:px-0" href="https://github.com/zanonaa/VansGo" target="_blank" rel="noopener noreferrer">GitHub</a>
            <a className="text-gray-400 hover:text-white text-sm transition-colors py-2 sm:py-0 px-2 sm:px-0" href="https://github.com/zanonaa/VansGo/releases" target="_blank" rel="noopener noreferrer">Releases</a>
          </div>
        </div>
      </div>
    </footer>
  );
}

