// Role helpers kept free of form/zod imports so read-only views stay light.
export function canWrite(role?: string) {
  return role === "developer" || role === "admin" || role === "owner";
}
