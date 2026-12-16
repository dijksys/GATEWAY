import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { CheckCircle2, Loader2, LogOut } from "lucide-react";
import { AuthLayout, secondaryButtonClass } from "../components/AuthLayout";
import { useAuth } from "../context/AuthContext";

export default function ContinuePage() {
  const navigate = useNavigate();
  const { user, logout } = useAuth();
  const [loading, setLoading] = useState(false);

  if (!user) return null;

  const handleLogout = async () => {
    setLoading(true);
    try {
      await logout();
    } catch {
      // La sesión local ya se limpió en AuthContext; navegamos igualmente a /login.
    } finally {
      navigate("/login", { replace: true });
    }
  };

  return (
    <AuthLayout
      tone="success"
      icon={<CheckCircle2 className="h-5 w-5" />}
      title="Desde aqui puedes seguir construyendo"
      subtitle="Tu identidad está verificada y tu sesión está activa."
    >
      <div className="rounded-2xl border border-zinc-200/80 bg-zinc-50 px-4 py-3.5">
        <p className="text-sm font-medium text-zinc-900">{user.full_name}</p>
        <p className="mt-0.5 truncate text-sm text-zinc-500">{user.email}</p>
      </div>

      <button type="button" onClick={handleLogout} disabled={loading} className={secondaryButtonClass}>
        {loading ? <Loader2 className="size-4 animate-spin" /> : <LogOut className="size-4" />}
        Cerrar sesión
      </button>
    </AuthLayout>
  );
}
