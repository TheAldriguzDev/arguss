import { useId, useState } from "react";
import {
  Area,
  AreaChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";
import type { Analytics } from "../types/analytics";
import type { Decision } from "../types/redemptions";

const decisions: {
  key: Decision;
  label: string;
  color: string;
  dash?: string;
}[] = [
  { key: "approved", label: "Approved", color: "#21966a" },
  { key: "rejected", label: "Rejected", color: "#db7676", dash: "5 3" },
  { key: "review", label: "In review", color: "#d4ac59", dash: "2 3" },
];

export function RedemptionActivity({
  series,
}: {
  series: Analytics["series"];
}) {
  const [period, setPeriod] = useState("14");
  const [selected, setSelected] = useState<Decision | "all">("all");
  const gradient = useId().replace(/:/g, "");
  const visible = decisions.filter(
    (d) => selected === "all" || d.key === selected,
  );

  return (
    <section className="card activity-card">
      <div className="card-heading">
        <div>
          <h2>Redemption activity</h2>
          <p>Coupon decisions over time</p>
        </div>
        <select
          aria-label="Chart period"
          value={period}
          onChange={(e) => setPeriod(e.target.value)}
        >
          <option value="14">Last 14 days</option>
          <option value="7">Last 7 days</option>
        </select>
      </div>
      <div
        className="chart-legend"
        role="group"
        aria-label="Show redemption decisions"
      >
        <button
          className="chart-series-button"
          aria-pressed={selected === "all"}
          onClick={() => setSelected("all")}
        >
          All decisions
        </button>
        {decisions.map((d) => (
          <button
            key={d.key}
            className="chart-series-button"
            aria-pressed={selected === d.key}
            onClick={() => setSelected(d.key)}
          >
            <i style={{ background: d.color }} />
            {d.label}
          </button>
        ))}
      </div>
      <p className="chart-hint">
        {selected === "all"
          ? "Select a decision to inspect lower-volume activity."
          : `${decisions.find((d) => d.key === selected)!.label} only · scale adjusted to this decision`}
      </p>
      <div
        className="area-chart"
        role="img"
        aria-label={`${selected === "all" ? "All coupon decisions" : decisions.find((d) => d.key === selected)!.label} over the last ${period} days`}
      >
        <ResponsiveContainer width="100%" height="100%">
          <AreaChart
            data={series.slice(-Number(period))}
            margin={{ top: 12, right: 10, left: -24, bottom: 0 }}
          >
            <defs>
              {decisions.map((d) => (
                <linearGradient
                  key={d.key}
                  id={`${gradient}-${d.key}`}
                  x1="0"
                  y1="0"
                  x2="0"
                  y2="1"
                >
                  <stop offset="0%" stopColor={d.color} stopOpacity={0.18} />
                  <stop offset="100%" stopColor={d.color} stopOpacity={0} />
                </linearGradient>
              ))}
            </defs>
            <CartesianGrid
              strokeDasharray="3 4"
              vertical={false}
              stroke="var(--border)"
            />
            <XAxis
              dataKey="date"
              tickFormatter={(d) =>
                new Date(d + "T12:00:00Z").toLocaleDateString("en-US", {
                  month: "short",
                  day: "numeric",
                })
              }
              axisLine={false}
              tickLine={false}
              minTickGap={32}
              tick={{ fontSize: 10, fill: "var(--muted)" }}
              dy={10}
            />
            <YAxis
              domain={[0, "auto"]}
              allowDecimals={false}
              axisLine={false}
              tickLine={false}
              tick={{ fontSize: 10, fill: "var(--muted)" }}
            />
            <Tooltip
              contentStyle={{
                background: "var(--panel)",
                border: "1px solid var(--border)",
                borderRadius: 8,
                fontSize: 12,
              }}
              labelFormatter={(s) =>
                new Date(String(s) + "T12:00:00Z").toLocaleDateString("en-US", {
                  month: "long",
                  day: "numeric",
                  year: "numeric",
                })
              }
            />
            {visible.map((d) => (
              <Area
                key={d.key}
                type="monotone"
                dataKey={d.key}
                name={d.label}
                stroke={d.color}
                strokeWidth={2.5}
                strokeDasharray={d.dash}
                fill={`url(#${gradient}-${d.key})`}
                dot={
                  d.key === "approved"
                    ? false
                    : { r: 2, fill: d.color, strokeWidth: 0 }
                }
                activeDot={{ r: 5 }}
                isAnimationActive={false}
              />
            ))}
          </AreaChart>
        </ResponsiveContainer>
      </div>
      <div className="chart-foot">
        <span>Daily redemption counts</span>
        <span>UTC dates</span>
      </div>
    </section>
  );
}
