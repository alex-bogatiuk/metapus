import { cn } from "@/lib/utils"

interface LogoIconProps {
  className?: string
  size?: number
}

export function LogoIcon({ className, size = 28 }: LogoIconProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 256 256"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      className={cn("metapus-logo cursor-pointer", className)}
      aria-label="Metapus logo"
    >
      <style>{`
        .metapus-logo-fill { fill: var(--logo-accent, #AB895A); }
        @keyframes metapus-wink {
          0%   { transform: scaleY(1); }
          40%  { transform: scaleY(0.05); }
          60%  { transform: scaleY(0.05); }
          100% { transform: scaleY(1); }
        }
        .metapus-logo-eye-right {
          transform-origin: center center;
          transform-box: fill-box;
        }
        .metapus-logo:hover .metapus-logo-eye-right {
          animation: metapus-wink 0.5s ease-in-out;
        }
      `}</style>
      <path
        className="metapus-logo-fill"
        d="M128 0C180.0 0.0 215.8 -1.3 236.5 19.5C257.3 40.2 256.0 76.0 256.0 128.0C256.0 180.0 257.3 215.8 236.5 236.5C215.8 257.3 180.0 256.0 128.0 256.0C76.0 256.0 40.2 257.3 19.5 236.5C-1.3 215.8 0.0 180.0 0.0 128.0C0.0 76.0 -1.3 40.2 19.5 19.5C40.2 -1.3 76.0 0.0 128.0 0.0Z"
      />
      <path
        fill="#FFFFFF"
        d="M130.8 224.9C139.4 223.8 148.6 218.1 151.4 210.7C153.8 204.3 151.2 200.3 146.2 197.0C142.1 194.2 136.2 189.6 137.8 183.8C139.0 179.5 142.7 176.3 145.6 176.3C153.9 176.0 162.4 208.5 194.0 204.1C203.0 202.8 211.4 197.9 217.2 190.8C223.4 183.2 226.6 173.0 224.4 163.5C222.4 154.9 215.8 146.7 207.0 145.3C194.7 143.4 190.2 152.5 186.5 158.5C182.8 164.7 179.4 168.5 172.7 167.9C165.6 167.3 162.3 161.9 162.4 154.9C162.5 145.0 168.6 137.3 175.4 127.9C186.7 112.4 196.7 95.8 198.3 76.8C199.1 66.6 197.6 55.7 191.9 47.4C187.0 40.2 179.0 35.0 170.4 32.4C159.8 29.1 148.4 29.8 137.5 32.0C127.8 33.9 118.5 37.0 109.6 41.0C93.3 48.4 78.0 59.0 69.0 74.5C64.0 83.2 60.9 93.5 62.7 103.2C64.4 112.0 70.1 120.3 76.2 127.1C84.1 136.0 93.1 144.0 93.1 155.8C93.1 168.4 83.7 176.9 72.5 176.9C63.4 176.9 57.2 171.7 57.2 164.7C57.2 160.4 60.3 156.5 65.8 155.8C70.9 155.2 75.9 155.5 75.7 150.0C75.5 146.0 71.6 143.3 67.6 141.7C58.1 138.0 47.4 141.3 40.4 148.1C33.4 154.9 30.1 165.1 31.1 174.9C32.0 184.0 36.6 192.7 43.6 198.5C51.2 204.9 61.4 208.0 71.1 206.6C96.7 203.1 102.2 177.6 109.6 176.4C115.4 175.4 116.2 182.8 113.0 189.7C109.7 196.5 105.1 203.0 108.5 211.8C111.8 220.4 121.7 226.1 130.8 224.9Z"
      />
      <ellipse className="metapus-logo-fill" cx="111.7" cy="103.2" rx="8.8" ry="13.3" />
      <ellipse className="metapus-logo-eye-right metapus-logo-fill" cx="152.2" cy="97.8" rx="8.7" ry="13.1" />
    </svg>
  )
}
