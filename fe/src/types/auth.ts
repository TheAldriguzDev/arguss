import type { PublicUser, User } from "./accounts";

export interface Credentials {
  email: string;
  password: string;
}

export interface SignupRequest extends Credentials {
  firstName: string;
  lastName: string;
  middleNames?: string;
}

export interface Session {
  token: string;
  user: PublicUser | User;
  expiresAt: string;
}
