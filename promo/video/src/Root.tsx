import React from 'react';
import { Composition, Still } from 'remotion';
import { Cover, FPS, Promo, plan } from './Promo';

export const Root: React.FC = () => (
	<>
		<Composition id="Promo" component={Promo} durationInFrames={plan().total} fps={FPS} width={1920} height={1080} defaultProps={{ vertical: false }} />
		<Composition id="PromoVertical" component={Promo} durationInFrames={plan().total} fps={FPS} width={1080} height={1920} defaultProps={{ vertical: true }} />
		<Still id="Cover" component={Cover} width={1920} height={1080} defaultProps={{ vertical: false }} />
		<Still id="CoverVertical" component={Cover} width={1080} height={1920} defaultProps={{ vertical: true }} />
	</>
);
